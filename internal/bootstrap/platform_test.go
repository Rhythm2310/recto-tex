package bootstrap_test

import (
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
)

func TestResolveTargetAllPlatforms(t *testing.T) {
	tests := []struct {
		name         string
		goos         string
		goarch       string
		libc         bootstrap.Libc
		wantPrimary  string
		wantFallback string
		wantBinDir   string
	}{
		{
			name:         "darwin arm64",
			goos:         "darwin",
			goarch:       "arm64",
			wantPrimary:  "TinyTeX-1-darwin-v2026.12.tar.xz",
			wantFallback: "TinyTeX-v2026.12.tgz",
			wantBinDir:   "universal-darwin",
		},
		{
			name:         "darwin amd64",
			goos:         "darwin",
			goarch:       "amd64",
			wantPrimary:  "TinyTeX-1-darwin-v2026.12.tar.xz",
			wantFallback: "TinyTeX-v2026.12.tgz",
			wantBinDir:   "universal-darwin",
		},
		{
			name:         "linux amd64 glibc",
			goos:         "linux",
			goarch:       "amd64",
			libc:         bootstrap.LibcGLibc,
			wantPrimary:  "TinyTeX-1-linux-x86_64-v2026.12.tar.xz",
			wantFallback: "TinyTeX-v2026.12.tar.gz",
			wantBinDir:   "x86_64-linux",
		},
		{
			name:         "linux arm64 glibc",
			goos:         "linux",
			goarch:       "arm64",
			libc:         bootstrap.LibcGLibc,
			wantPrimary:  "TinyTeX-1-linux-arm64-v2026.12.tar.xz",
			wantFallback: "TinyTeX-linux-arm64-v2026.12.tar.xz",
			wantBinDir:   "aarch64-linux",
		},
		{
			name:         "linux amd64 musl",
			goos:         "linux",
			goarch:       "amd64",
			libc:         bootstrap.LibcMusl,
			wantPrimary:  "TinyTeX-1-linuxmusl-x86_64-v2026.12.tar.xz",
			wantFallback: "TinyTeX-linuxmusl-x86_64-v2026.12.tar.xz",
			wantBinDir:   "x86_64-linuxmusl",
		},
		{
			name:         "windows amd64",
			goos:         "windows",
			goarch:       "amd64",
			wantPrimary:  "TinyTeX-v2026.12.zip",
			wantFallback: "TinyTeX-1-v2026.12.zip",
			wantBinDir:   "windows",
		},
		{
			name:         "windows arm64",
			goos:         "windows",
			goarch:       "arm64",
			wantPrimary:  "TinyTeX-v2026.12.zip",
			wantFallback: "TinyTeX-1-v2026.12.zip",
			wantBinDir:   "windows",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			target, err := bootstrap.ResolveTarget(tc.goos, tc.goarch, tc.libc, "v2026.12")
			if err != nil {
				t.Fatalf("ResolveTarget() error: %v", err)
			}
			if len(target.AssetNames) < 2 {
				t.Fatalf("expected >=2 asset candidates, got %v", target.AssetNames)
			}
			if target.AssetNames[0] != tc.wantPrimary {
				t.Fatalf("primary asset = %q, want %q", target.AssetNames[0], tc.wantPrimary)
			}
			if target.AssetNames[1] != tc.wantFallback {
				t.Fatalf("fallback asset = %q, want %q", target.AssetNames[1], tc.wantFallback)
			}
			if target.ExpectedBinDir != tc.wantBinDir {
				t.Fatalf("ExpectedBinDir = %q, want %q", target.ExpectedBinDir, tc.wantBinDir)
			}
		})
	}
}

func TestDetectLibcFromELFInterp(t *testing.T) {
	muslELF := buildMinimalELF64("/lib/ld-musl-x86_64.so.1")
	if got := bootstrap.DetectLibcFromELF(muslELF); got != bootstrap.LibcMusl {
		t.Fatalf("DetectLibcFromELF(musl) = %v, want %v", got, bootstrap.LibcMusl)
	}

	glibcELF := buildMinimalELF64("/lib64/ld-linux-x86-64.so.2")
	if got := bootstrap.DetectLibcFromELF(glibcELF); got != bootstrap.LibcGLibc {
		t.Fatalf("DetectLibcFromELF(glibc) = %v, want %v", got, bootstrap.LibcGLibc)
	}
}

func TestDiscoverBinDir(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin", "x86_64-linux")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lualatex", "tlmgr"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := bootstrap.DiscoverBinDir(root)
	if err != nil {
		t.Fatalf("DiscoverBinDir() error: %v", err)
	}
	if got != binDir {
		t.Fatalf("DiscoverBinDir() = %q, want %q", got, binDir)
	}
}

func buildMinimalELF64(interp string) []byte {
	const ehdrSize = 64
	const phdrSize = 56
	interpBytes := append([]byte(interp), 0)
	buf := make([]byte, ehdrSize+phdrSize+len(interpBytes))

	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = byte(elf.ELFCLASS64)
	buf[5] = byte(elf.ELFDATA2LSB)
	buf[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(elf.EM_X86_64))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(buf[32:40], ehdrSize) // e_phoff
	binary.LittleEndian.PutUint16(buf[52:54], ehdrSize) // e_ehsize
	binary.LittleEndian.PutUint16(buf[54:56], phdrSize) // e_phentsize
	binary.LittleEndian.PutUint16(buf[56:58], 1)        // e_phnum

	// PT_INTERP program header at offset ehdrSize
	ph := buf[ehdrSize:]
	binary.LittleEndian.PutUint32(ph[0:4], uint32(elf.PT_INTERP))
	binary.LittleEndian.PutUint32(ph[4:8], uint32(elf.PF_R))
	binary.LittleEndian.PutUint64(ph[8:16], ehdrSize+phdrSize)        // p_offset
	binary.LittleEndian.PutUint64(ph[32:40], uint64(len(interpBytes))) // p_filesz
	binary.LittleEndian.PutUint64(ph[40:48], uint64(len(interpBytes))) // p_memsz

	copy(buf[ehdrSize+phdrSize:], interpBytes)
	return buf
}
