package bootstrap_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/ulikunitz/xz"
)

type tarEntrySpec struct {
	name     string
	typeflag byte
	body     string
	linkname string
	mode     int64
}

func makeTarGzFile(t *testing.T, dir, filename string, entries []tarEntrySpec) string {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	writeTarEntries(t, gw, entries)
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, filename)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func makeTarXzFile(t *testing.T, dir, filename string, entries []tarEntrySpec) string {
	t.Helper()
	var buf bytes.Buffer
	xw, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	writeTarEntries(t, xw, entries)
	if err := xw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, filename)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeTarEntries(t *testing.T, dst interface{ Write([]byte) (int, error) }, entries []tarEntrySpec) {
	t.Helper()
	tw := tar.NewWriter(dst)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: tf,
			Mode:     mode,
			Size:     int64(len(e.body)),
			Linkname: e.linkname,
		}
		if tf == tar.TypeDir {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
}

func makeZipFile(t *testing.T, dir, filename string, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, filename)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractHappyPathsTarGzTarXzAndZip(t *testing.T) {
	srcDir := t.TempDir()

	tgz := makeTarGzFile(t, srcDir, "tinytex.tar.gz", []tarEntrySpec{
		{name: ".TinyTeX/", typeflag: tar.TypeDir, mode: 0o755},
		{name: ".TinyTeX/bin/x86_64-linux/lualatex", body: "#!/bin/sh\necho ok\n", mode: 0o755},
		{name: ".TinyTeX/texmf-dist/tex/plain.tex", body: "% plain\n", mode: 0o644},
	})
	tgzOut := filepath.Join(t.TempDir(), "staging-tgz")
	if err := bootstrap.Extract(context.Background(), tgz, tgzOut); err != nil {
		t.Fatalf("Extract(.tar.gz) error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tgzOut, "bin", "x86_64-linux", "lualatex")); err != nil {
		t.Fatalf("expected root-stripped binary in staging dir: %v", err)
	}

	txz := makeTarXzFile(t, srcDir, "tinytex.tar.xz", []tarEntrySpec{
		{name: "TinyTeX/bin/universal-darwin/lualatex", body: "#!/bin/sh\n", mode: 0o755},
	})
	txzOut := filepath.Join(t.TempDir(), "staging-txz")
	if err := bootstrap.Extract(context.Background(), txz, txzOut); err != nil {
		t.Fatalf("Extract(.tar.xz) error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(txzOut, "bin", "universal-darwin", "lualatex")); err != nil {
		t.Fatalf("expected root-stripped binary from tar.xz: %v", err)
	}

	zp := makeZipFile(t, srcDir, "tinytex.zip", map[string]string{
		"TinyTeX/bin/windows/lualatex.exe": "MZ",
		"TinyTeX/texmf-dist/doc.txt":       "hello",
	})
	zipOut := filepath.Join(t.TempDir(), "staging-zip")
	if err := bootstrap.Extract(context.Background(), zp, zipOut); err != nil {
		t.Fatalf("Extract(.zip) error: %v", err)
	}
	// #nosec G304 -- zipOut is inside t.TempDir().
	got, err := os.ReadFile(filepath.Join(zipOut, "bin", "windows", "lualatex.exe"))
	if err != nil || string(got) != "MZ" {
		t.Fatalf("expected root-stripped zip entry, err=%v got=%q", err, string(got))
	}
}

func TestExtractRejectsZipSlipTarSlipAndSymlinkEscapes(t *testing.T) {
	srcDir := t.TempDir()

	tests := []struct {
		name    string
		archive string
	}{
		{
			name: "tar.gz dotdot traversal",
			archive: makeTarGzFile(t, srcDir, "slip.tar.gz", []tarEntrySpec{
				{name: "TinyTeX/../../etc/passwd", body: "pwn"},
			}),
		},
		{
			name: "tar.xz dotdot traversal",
			archive: makeTarXzFile(t, srcDir, "slip.tar.xz", []tarEntrySpec{
				{name: "../escape.txt", body: "pwn"},
			}),
		},
		{
			name: "tar.gz absolute path",
			archive: makeTarGzFile(t, srcDir, "abs.tar.gz", []tarEntrySpec{
				{name: "/etc/passwd", body: "pwn"},
			}),
		},
		{
			name: "tar.gz relative symlink escape",
			archive: makeTarGzFile(t, srcDir, "symrel.tar.gz", []tarEntrySpec{
				{name: "TinyTeX/bin/badlink", typeflag: tar.TypeSymlink, linkname: "../../../etc/passwd"},
			}),
		},
		{
			name: "tar.gz absolute symlink escape",
			archive: makeTarGzFile(t, srcDir, "symabs.tar.gz", []tarEntrySpec{
				{name: "TinyTeX/badlink", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			}),
		},
		{
			name: "tar.gz hardlink escape",
			archive: makeTarGzFile(t, srcDir, "hardlink.tar.gz", []tarEntrySpec{
				{name: "TinyTeX/hard", typeflag: tar.TypeLink, linkname: "../../etc/passwd"},
			}),
		},
		{
			name: "tar.gz device node rejected",
			archive: makeTarGzFile(t, srcDir, "dev.tar.gz", []tarEntrySpec{
				{name: "TinyTeX/devnull", typeflag: tar.TypeChar},
			}),
		},
		{
			name: "zip dotdot traversal",
			archive: makeZipFile(t, srcDir, "slip.zip", map[string]string{
				"TinyTeX/../../evil.txt": "pwn",
			}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "staging")
			err := bootstrap.Extract(context.Background(), tc.archive, out)
			if !errors.Is(err, manifest.ErrPathTraversal) {
				t.Fatalf("expected ErrPathTraversal (E0503), got %v", err)
			}
		})
	}
}
