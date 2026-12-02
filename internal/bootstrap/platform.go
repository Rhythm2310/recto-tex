// Package bootstrap handles cross-platform TinyTeX discovery, verified
// downloading, hardened archive extraction, locking, and initial provisioning.
package bootstrap

import (
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

// Libc identifies the C library flavor on Linux hosts.
type Libc string

const (
	LibcUnknown Libc = ""
	LibcGLibc   Libc = "glibc"
	LibcMusl    Libc = "musl"
)

// Target describes the resolved OS, architecture, libc, and TinyTeX asset names.
type Target struct {
	GOOS           string
	GOARCH         string
	Libc           Libc
	Version        string
	AssetNames     []string
	ExpectedBinDir string
}

// DetectCurrentTarget inspects runtime.GOOS, runtime.GOARCH, and Linux libc to
// return the matching TinyTeX target metadata.
func DetectCurrentTarget(version string) (Target, error) {
	if version == "" {
		version = manifest.DefaultTinyTeXVersion
	}
	var libc Libc
	if runtime.GOOS == "linux" {
		libc = DetectLinuxLibc()
	}
	return ResolveTarget(runtime.GOOS, runtime.GOARCH, libc, version)
}

// ResolveTarget maps an OS/Arch/Libc tuple and release tag to TinyTeX asset
// candidates and expected bin/<platform> subdirectory per SPEC.md §2.1.
func ResolveTarget(goos, goarch string, libc Libc, version string) (Target, error) {
	if version == "" {
		version = manifest.DefaultTinyTeXVersion
	}
	t := Target{
		GOOS:    goos,
		GOARCH:  goarch,
		Libc:    libc,
		Version: version,
	}

	switch goos {
	case "darwin":
		if goarch != "arm64" && goarch != "amd64" {
			return Target{}, fmt.Errorf("%w: unsupported darwin arch %s", manifest.ErrBootstrap, goarch)
		}
		t.AssetNames = []string{
			fmt.Sprintf("TinyTeX-1-darwin-%s.tar.xz", version),
			fmt.Sprintf("TinyTeX-%s.tgz", version),
		}
		t.ExpectedBinDir = "universal-darwin"
	case "linux":
		switch {
		case goarch == "amd64" && libc == LibcMusl:
			t.AssetNames = []string{
				fmt.Sprintf("TinyTeX-1-linuxmusl-x86_64-%s.tar.xz", version),
				fmt.Sprintf("TinyTeX-linuxmusl-x86_64-%s.tar.xz", version),
			}
			t.ExpectedBinDir = "x86_64-linuxmusl"
		case goarch == "amd64":
			t.Libc = LibcGLibc
			t.AssetNames = []string{
				fmt.Sprintf("TinyTeX-1-linux-x86_64-%s.tar.xz", version),
				fmt.Sprintf("TinyTeX-%s.tar.gz", version),
			}
			t.ExpectedBinDir = "x86_64-linux"
		case goarch == "arm64":
			if libc == LibcUnknown {
				t.Libc = LibcGLibc
			}
			t.AssetNames = []string{
				fmt.Sprintf("TinyTeX-1-linux-arm64-%s.tar.xz", version),
				fmt.Sprintf("TinyTeX-linux-arm64-%s.tar.xz", version),
			}
			t.ExpectedBinDir = "aarch64-linux"
		default:
			return Target{}, fmt.Errorf("%w: unsupported linux arch %s", manifest.ErrBootstrap, goarch)
		}
	case "windows":
		if goarch != "amd64" && goarch != "arm64" {
			return Target{}, fmt.Errorf("%w: unsupported windows arch %s", manifest.ErrBootstrap, goarch)
		}
		t.AssetNames = []string{
			fmt.Sprintf("TinyTeX-%s.zip", version),
			fmt.Sprintf("TinyTeX-1-%s.zip", version),
		}
		t.ExpectedBinDir = "windows"
	default:
		return Target{}, fmt.Errorf("%w: unsupported OS %s/%s", manifest.ErrBootstrap, goos, goarch)
	}

	return t, nil
}

// DetectLinuxLibc inspects /lib/ld-musl-*.so.1, /proc/self/exe ELF PT_INTERP,
// and /etc/alpine-release without spawning external processes.
func DetectLinuxLibc() Libc {
	if matches, err := filepath.Glob("/lib/ld-musl-*.so.1"); err == nil && len(matches) > 0 {
		return LibcMusl
	}
	if exeBytes, err := os.ReadFile("/proc/self/exe"); err == nil {
		if libc := DetectLibcFromELF(exeBytes); libc != LibcUnknown {
			return libc
		}
	}
	if _, err := os.Stat("/etc/alpine-release"); err == nil {
		return LibcMusl
	}
	return LibcGLibc
}

// DetectLibcFromELF inspects an ELF binary's PT_INTERP header to distinguish musl vs glibc.
func DetectLibcFromELF(raw []byte) Libc {
	f, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		return LibcUnknown
	}
	defer func() { _ = f.Close() }()

	for _, prog := range f.Progs {
		if prog.Type != elf.PT_INTERP {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(prog.Open(), 512))
		if err != nil {
			continue
		}
		interp := strings.TrimRight(string(data), "\x00\r\n ")
		if strings.Contains(interp, "ld-musl") {
			return LibcMusl
		}
		if strings.Contains(interp, "ld-linux") || strings.Contains(interp, "ld.so") {
			return LibcGLibc
		}
	}
	return LibcUnknown
}

// DiscoverBinDir scans <root>/bin/*/ for lualatex(.exe) and returns the matching
// directory path.
func DiscoverBinDir(root string) (string, error) {
	binRoot := filepath.Join(root, "bin")
	entries, err := os.ReadDir(binRoot)
	if err != nil {
		return "", manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("read TinyTeX bin dir %s", binRoot), err)
	}

	lualatexCandidates := []string{"lualatex", "lualatex.exe"}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidateDir := filepath.Join(binRoot, entry.Name())
		for _, binName := range lualatexCandidates {
			info, statErr := os.Stat(filepath.Join(candidateDir, binName))
			if statErr == nil && !info.IsDir() {
				return candidateDir, nil
			}
		}
	}
	return "", fmt.Errorf("%w: could not locate lualatex binary under %s", manifest.ErrBootstrap, binRoot)
}
