package engine_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/engine"
)

func TestBuildLuaLaTeXSpecFlagsAndIsolatedEnv(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, ".recto", "cache", "abc123")
	binDir := filepath.Join(t.TempDir(), "tinytex", "bin", "x86_64-linux")
	texmfVar := filepath.Join(t.TempDir(), "texmf-var")

	ws := engine.Workspace{
		ProjectRoot: root,
		EntryRel:    "main.tex",
		Jobname:     "paper",
		CacheDir:    cacheDir,
	}
	tc := bootstrap.Toolchain{
		BinDir:       binDir,
		TexmfVarDir:  texmfVar,
		LuaLaTeXPath: filepath.Join(binDir, "lualatex"),
	}

	spec := engine.BuildLuaLaTeXSpec(engine.RunRequest{
		Workspace:   ws,
		Toolchain:   tc,
		SyncTeX:     true,
		ShellEscape: false,
		FontDirs:    []string{"./fonts"},
		BaseEnv:     []string{"PATH=/usr/bin", "OSFONTDIR=/sys/fonts"},
	})

	if spec.Path != tc.LuaLaTeXPath {
		t.Fatalf("Path = %q, want %q", spec.Path, tc.LuaLaTeXPath)
	}
	if spec.Dir != root {
		t.Fatalf("Dir = %q, want %q", spec.Dir, root)
	}

	wantArgs := []string{
		"-interaction=nonstopmode",
		"-halt-on-error",
		"-file-line-error",
		"-recorder",
		"-output-directory=" + cacheDir,
		"-synctex=1",
		"-no-shell-escape",
		"-jobname=paper",
		"main.tex",
	}
	if !slices.Equal(spec.Args, wantArgs) {
		t.Fatalf("Args = %v, want %v", spec.Args, wantArgs)
	}

	envMap := make(map[string]string)
	for _, kv := range spec.Env {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			envMap[k] = v
		}
	}

	sep := string(os.PathListSeparator)
	if envMap["max_print_line"] != "10000" || envMap["error_line"] != "254" || envMap["half_error_line"] != "238" {
		t.Fatalf("unexpected TeX line env: %v", envMap)
	}
	if envMap["TEXMFOUTPUT"] != cacheDir || envMap["TEXMFVAR"] != texmfVar {
		t.Fatalf("unexpected TEXMFOUTPUT/TEXMFVAR: %v", envMap)
	}
	for _, k := range []string{"TEXINPUTS", "BIBINPUTS", "BSTINPUTS", "LUAINPUTS"} {
		want := root + "//" + sep + cacheDir + sep
		if envMap[k] != want {
			t.Fatalf("%s = %q, want %q", k, envMap[k], want)
		}
	}
	if !strings.HasPrefix(envMap["PATH"], binDir+sep) {
		t.Fatalf("expected BinDir prepended to PATH, got %q", envMap["PATH"])
	}
	wantFonts := filepath.Join(root, "fonts") + sep + "/sys/fonts"
	if envMap["OSFONTDIR"] != wantFonts {
		t.Fatalf("OSFONTDIR = %q, want %q", envMap["OSFONTDIR"], wantFonts)
	}

	// ShellEscape=true and SyncTeX=false toggles flags accurately.
	spec2 := engine.BuildLuaLaTeXSpec(engine.RunRequest{
		Workspace:   ws,
		Toolchain:   tc,
		SyncTeX:     false,
		ShellEscape: true,
	})
	if !slices.Contains(spec2.Args, "-shell-escape") || !slices.Contains(spec2.Args, "-synctex=0") {
		t.Fatalf("expected -shell-escape and -synctex=0, got %v", spec2.Args)
	}
}
