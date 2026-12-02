package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

const (
	maxDownloadRetries  = 4
	defaultBaseBackoff  = 1 * time.Second
	downloadBufferBytes = 64 * 1024
)

// DownloadRequest configures a verified streaming download.
type DownloadRequest struct {
	Client       *http.Client
	URL          string
	DestPath     string
	ExpectedSHA  string
	Theme        *ui.Theme
	ProgressText string
	BaseBackoff  time.Duration
}

// Download streams req.URL to req.DestPath via a .part staging file, retrying
// transient failures with Range resume and verifying ExpectedSHA before commit.
func Download(ctx context.Context, req DownloadRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parsedURL, err := url.Parse(req.URL)
	if err != nil || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") {
		return fmt.Errorf("%w: invalid download URL %q", manifest.ErrBootstrap, req.URL)
	}
	expectedSHA := strings.ToLower(strings.TrimSpace(req.ExpectedSHA))
	if len(expectedSHA) != 64 {
		return fmt.Errorf("%w: invalid expected SHA-256 digest %q", manifest.ErrBootstrap, req.ExpectedSHA)
	}

	client := req.Client
	if client == nil {
		client = NewHTTPClient()
	}
	baseBackoff := req.BaseBackoff
	if baseBackoff <= 0 {
		baseBackoff = defaultBaseBackoff
	}

	destDir := filepath.Dir(req.DestPath)
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create download directory %s", destDir), err)
	}

	partPath := req.DestPath + ".part"
	var lastErr error

	for attempt := 0; attempt <= maxDownloadRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 0 {
			delay := backoffDelay(baseBackoff, attempt-1)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		retryable, attemptErr := downloadAttempt(ctx, client, parsedURL.String(), partPath, expectedSHA, req.Theme, req.ProgressText)
		if attemptErr == nil {
			if err := os.Rename(partPath, req.DestPath); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("promote download %s", req.DestPath), err)
			}
			return nil
		}
		if errors.Is(attemptErr, context.Canceled) || errors.Is(attemptErr, context.DeadlineExceeded) {
			return attemptErr
		}
		if errors.Is(attemptErr, manifest.ErrChecksumMismatch) {
			_ = os.Remove(partPath)
			return attemptErr
		}
		lastErr = attemptErr
		if !retryable {
			break
		}
	}

	return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("download %s", req.URL), lastErr)
}

func downloadAttempt(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	partPath string,
	expectedSHA string,
	theme *ui.Theme,
	progressText string,
) (retryable bool, err error) {
	var offset int64
	if info, statErr := os.Stat(partPath); statErr == nil && !info.IsDir() {
		offset = info.Size()
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, err
	}
	httpReq.Header.Set("User-Agent", "recto-bootstrap")
	if offset > 0 {
		httpReq.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	// #nosec G704 -- URL scheme is validated and originates from manifest or mirror config.
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return true, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		_ = os.Remove(partPath)
		return true, fmt.Errorf("HTTP 416 range reset")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	openFlags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	totalBytes := resp.ContentLength
	resumed := false
	if resp.StatusCode == http.StatusPartialContent && offset > 0 {
		openFlags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		resumed = true
		if totalBytes > 0 {
			totalBytes += offset
		}
	} else {
		offset = 0
	}

	// #nosec G304 -- partPath is constructed from DestPath + ".part".
	out, err := os.OpenFile(filepath.Clean(partPath), openFlags, 0o600)
	if err != nil {
		return false, err
	}

	var pb *ui.Progress
	if theme != nil && progressText != "" {
		pb = ui.NewProgress(theme, progressText, totalBytes)
		if offset > 0 {
			pb.Set(offset)
		}
	}

	hasher := sha256.New()
	var dst io.Writer = out
	if !resumed {
		dst = io.MultiWriter(out, hasher)
	}

	buf := make([]byte, downloadBufferBytes)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				_ = out.Close()
				return false, writeErr
			}
			if pb != nil {
				pb.Add(int64(n))
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			_ = out.Close()
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return true, readErr
		}
	}

	if err := out.Close(); err != nil {
		return false, err
	}

	var actualSHA string
	if !resumed {
		actualSHA = hex.EncodeToString(hasher.Sum(nil))
	} else {
		actualSHA, err = hashFileSHA256(partPath)
		if err != nil {
			return false, err
		}
	}

	if actualSHA != expectedSHA {
		return false, fmt.Errorf("%w: expected %s, got %s", manifest.ErrChecksumMismatch, expectedSHA, actualSHA)
	}
	if pb != nil {
		pb.Finish()
	}
	return false, nil
}

func hashFileSHA256(path string) (string, error) {
	// #nosec G304 -- internal helper hashes staging .part file.
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func backoffDelay(base time.Duration, retryIdx int) time.Duration {
	if retryIdx < 0 {
		retryIdx = 0
	}
	if retryIdx > 6 {
		retryIdx = 6
	}
	d := base << retryIdx
	// Deterministic ~12.5% jitter offset without needing math/rand state.
	return d + d/8
}
