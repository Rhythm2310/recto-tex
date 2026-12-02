package bootstrap

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/ulikunitz/xz"
)

const maxEntryExtractBytes int64 = 512 << 20 // 512 MiB per archive entry cap

// Extract unpacks a .tar.xz, .tar.gz, .tgz, or .zip TinyTeX archive into
// stagingDir with Zip-Slip, Tar-Slip, and symlink-escape protection (E0503).
func Extract(ctx context.Context, archivePath, stagingDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	absStaging, err := filepath.Abs(stagingDir)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, "resolve staging path", err)
	}
	if err := os.MkdirAll(absStaging, 0o750); err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create staging dir %s", absStaging), err)
	}

	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(ctx, archivePath, absStaging)
	case strings.HasSuffix(lower, ".tar.xz"):
		return extractTarXZ(ctx, archivePath, absStaging)
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return extractTarGZ(ctx, archivePath, absStaging)
	default:
		return fmt.Errorf("%w: unsupported archive format %s", manifest.ErrBootstrap, filepath.Base(archivePath))
	}
}

func extractTarGZ(ctx context.Context, archivePath, absStaging string) error {
	// #nosec G304 -- archivePath is validated by bootstrap caller inside DownloadsDir.
	f, err := os.Open(filepath.Clean(archivePath))
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open archive %s", archivePath), err)
	}
	defer func() { _ = f.Close() }()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open gzip reader %s", archivePath), err)
	}
	defer func() { _ = gr.Close() }()

	return extractTarStream(ctx, tar.NewReader(gr), absStaging)
}

func extractTarXZ(ctx context.Context, archivePath, absStaging string) error {
	// #nosec G304 -- archivePath is validated by bootstrap caller inside DownloadsDir.
	f, err := os.Open(filepath.Clean(archivePath))
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open archive %s", archivePath), err)
	}
	defer func() { _ = f.Close() }()

	xr, err := xz.NewReader(f)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open xz reader %s", archivePath), err)
	}
	return extractTarStream(ctx, tar.NewReader(xr), absStaging)
}

func extractTarStream(ctx context.Context, tr *tar.Reader, absStaging string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return manifest.WrapCode(manifest.ErrBootstrap, "read tar header", err)
		}

		destPath, skip, err := safeEntryDest(absStaging, hdr.Name)
		if err != nil {
			return err
		}
		if skip {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destPath, 0o750); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("mkdir %s", destPath), err)
			}
		case tar.TypeReg:
			mode := sanitizeFileMode(hdr.FileInfo().Mode(), false)
			if err := writeExtractedFile(destPath, mode, tr); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := validateSymlinkTarget(absStaging, destPath, hdr.Linkname); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("mkdir parent %s", destPath), err)
			}
			_ = os.Remove(destPath)
			if err := os.Symlink(hdr.Linkname, destPath); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create symlink %s", destPath), err)
			}
		case tar.TypeLink:
			linkTarget, skipLink, err := safeEntryDest(absStaging, hdr.Linkname)
			if err != nil || skipLink {
				if err != nil {
					return err
				}
				return fmt.Errorf("%w: invalid hardlink target %q", manifest.ErrPathTraversal, hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("mkdir parent %s", destPath), err)
			}
			_ = os.Remove(destPath)
			if err := os.Link(linkTarget, destPath); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create hardlink %s", destPath), err)
			}
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		default:
			return fmt.Errorf("%w: unsupported or unsafe tar entry type %q for %q", manifest.ErrPathTraversal, hdr.Typeflag, hdr.Name)
		}
	}
}

func extractZip(ctx context.Context, archivePath, absStaging string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open zip %s", archivePath), err)
	}
	defer func() { _ = zr.Close() }()

	for _, zf := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		destPath, skip, err := safeEntryDest(absStaging, zf.Name)
		if err != nil {
			return err
		}
		if skip {
			continue
		}

		if zf.Mode()&os.ModeSymlink != 0 {
			rc, err := zf.Open()
			if err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open zip symlink %s", zf.Name), err)
			}
			targetBytes, readErr := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			if readErr != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("read zip symlink %s", zf.Name), readErr)
			}
			linkTarget := string(targetBytes)
			if err := validateSymlinkTarget(absStaging, destPath, linkTarget); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("mkdir parent %s", destPath), err)
			}
			_ = os.Remove(destPath)
			if err := os.Symlink(linkTarget, destPath); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create symlink %s", destPath), err)
			}
			continue
		}

		if zf.FileInfo().IsDir() || strings.HasSuffix(zf.Name, "/") {
			if err := os.MkdirAll(destPath, 0o750); err != nil {
				return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("mkdir %s", destPath), err)
			}
			continue
		}

		rc, err := zf.Open()
		if err != nil {
			return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open zip entry %s", zf.Name), err)
		}
		mode := sanitizeFileMode(zf.Mode(), false)
		writeErr := writeExtractedFile(destPath, mode, rc)
		closeErr := rc.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("close zip entry %s", zf.Name), closeErr)
		}
	}
	return nil
}

func writeExtractedFile(destPath string, mode os.FileMode, src io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("mkdir parent %s", destPath), err)
	}
	// #nosec G304 -- destPath was verified contained within absStaging by safeEntryDest.
	out, err := os.OpenFile(filepath.Clean(destPath), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create file %s", destPath), err)
	}
	limited := io.LimitReader(src, maxEntryExtractBytes+1)
	written, copyErr := io.Copy(out, limited)
	closeErr := out.Close()
	if copyErr != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("write file %s", destPath), copyErr)
	}
	if written > maxEntryExtractBytes {
		return fmt.Errorf("%w: archive entry %s exceeds max size", manifest.ErrPathTraversal, destPath)
	}
	if closeErr != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("close file %s", destPath), closeErr)
	}
	return nil
}

func safeEntryDest(absStaging, rawName string) (destPath string, skip bool, err error) {
	slashName := strings.ReplaceAll(rawName, "\\", "/")
	if slashName == "" || strings.HasPrefix(slashName, "/") || hasWindowsDrive(slashName) {
		return "", false, fmt.Errorf("%w: unsafe archive entry path %q", manifest.ErrPathTraversal, rawName)
	}
	for _, seg := range strings.Split(slashName, "/") {
		if seg == ".." {
			return "", false, fmt.Errorf("%w: path traversal in archive entry %q", manifest.ErrPathTraversal, rawName)
		}
	}

	cleaned := path.Clean(strings.TrimPrefix(slashName, "./"))
	if cleaned == "." || cleaned == "" {
		return "", true, nil
	}

	// Strip TinyTeX wrapper root directory (.TinyTeX/ or TinyTeX/).
	switch {
	case cleaned == "TinyTeX" || cleaned == ".TinyTeX":
		return "", true, nil
	case strings.HasPrefix(cleaned, "TinyTeX/"):
		cleaned = strings.TrimPrefix(cleaned, "TinyTeX/")
	case strings.HasPrefix(cleaned, ".TinyTeX/"):
		cleaned = strings.TrimPrefix(cleaned, ".TinyTeX/")
	}
	if cleaned == "" || cleaned == "." {
		return "", true, nil
	}

	destPath = filepath.Join(absStaging, filepath.FromSlash(cleaned))
	if !isContainedPath(absStaging, destPath) {
		return "", false, fmt.Errorf("%w: archive entry %q escapes staging root", manifest.ErrPathTraversal, rawName)
	}
	return destPath, false, nil
}

func validateSymlinkTarget(absStaging, linkPath, linkTarget string) error {
	slashTarget := strings.ReplaceAll(linkTarget, "\\", "/")
	if slashTarget == "" || strings.HasPrefix(slashTarget, "/") || hasWindowsDrive(slashTarget) {
		return fmt.Errorf("%w: absolute symlink target %q in %q", manifest.ErrPathTraversal, linkTarget, linkPath)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), filepath.FromSlash(slashTarget)))
	if !isContainedPath(absStaging, resolved) {
		return fmt.Errorf("%w: symlink %q -> %q escapes staging root", manifest.ErrPathTraversal, linkPath, linkTarget)
	}
	return nil
}

func isContainedPath(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasWindowsDrive(p string) bool {
	return len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':'
}

func sanitizeFileMode(mode os.FileMode, isDir bool) os.FileMode {
	masked := mode & 0o755
	if isDir {
		return 0o750
	}
	if masked == 0 {
		return 0o644
	}
	// Preserve owner executable bit when present so extracted TeX binaries run on Unix.
	if masked&0o100 != 0 {
		return 0o755
	}
	return 0o644
}
