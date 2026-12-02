package bootstrap_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestDownloadVerifiesSHA256AndDeletesBadPart(t *testing.T) {
	payload := []byte("tinytex-archive-payload-bytes")
	goodSum := sha256Hex(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "TinyTeX.tar.gz")

	var out bytes.Buffer
	theme := ui.NewTheme(ui.ThemeOptions{Out: &out, ErrOut: &out, Getenv: func(string) string { return "" }, IsTTY: func(io.Writer) bool { return false }})

	// Happy path
	err := bootstrap.Download(context.Background(), bootstrap.DownloadRequest{
		Client:       srv.Client(),
		URL:          srv.URL + "/TinyTeX.tar.gz",
		DestPath:     dest,
		ExpectedSHA:  goodSum,
		Theme:        theme,
		ProgressText: "Downloading TinyTeX",
		BaseBackoff:  5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Download() happy path error: %v", err)
	}
	// #nosec G304 -- dest is inside t.TempDir().
	gotBytes, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("downloaded file mismatch: err=%v len=%d", err, len(gotBytes))
	}

	// Corrupted checksum must return ErrChecksumMismatch and remove .part
	badDest := filepath.Join(dir, "bad.tar.gz")
	err = bootstrap.Download(context.Background(), bootstrap.DownloadRequest{
		Client:      srv.Client(),
		URL:         srv.URL + "/bad.tar.gz",
		DestPath:    badDest,
		ExpectedSHA: strings.Repeat("0", 64),
		BaseBackoff: 5 * time.Millisecond,
	})
	if !errors.Is(err, manifest.ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	if _, statErr := os.Stat(badDest + ".part"); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected .part file to be deleted on checksum mismatch, statErr=%v", statErr)
	}
	if _, statErr := os.Stat(badDest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected dest file not to exist on checksum mismatch, statErr=%v", statErr)
	}
}

func TestDownloadRetry503AndRangeResume(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), 512) // 8 KiB
	goodSum := sha256Hex(payload)

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		if n == 2 {
			// Write first 2048 bytes and truncate connection abruptly.
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:2048])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, err := hj.Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		rangeHdr := r.Header.Get("Range")
		if rangeHdr == "bytes=2048-" {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 2048-%d/%d", len(payload)-1, len(payload)))
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)-2048))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[2048:])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "resumed.tar.gz")
	err := bootstrap.Download(context.Background(), bootstrap.DownloadRequest{
		Client:      srv.Client(),
		URL:         srv.URL + "/resumed.tar.gz",
		DestPath:    dest,
		ExpectedSHA: goodSum,
		BaseBackoff: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Download() retry+resume error: %v", err)
	}
	if attempts.Load() < 3 {
		t.Fatalf("expected >=3 attempts, got %d", attempts.Load())
	}
	// #nosec G304 -- dest is inside t.TempDir().
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("resumed payload mismatch: err=%v len=%d", err, len(got))
	}
}

func TestDownloadContextCanceled(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()

	dest := filepath.Join(t.TempDir(), "canceled.tar.gz")
	err := bootstrap.Download(ctx, bootstrap.DownloadRequest{
		Client:      srv.Client(),
		URL:         srv.URL + "/canceled.tar.gz",
		DestPath:    dest,
		ExpectedSHA: strings.Repeat("a", 64),
		BaseBackoff: 5 * time.Millisecond,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
