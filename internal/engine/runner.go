package engine

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/proc"
)

// RunRequest describes a single lualatex invocation.
type RunRequest struct {
	Workspace   Workspace
	Toolchain   bootstrap.Toolchain
	SyncTeX     bool
	ShellEscape bool
	FontDirs    []string
	BaseEnv     []string
	Stdout      io.Writer
	Stderr      io.Writer
}

// BuildLuaLaTeXSpec constructs a proc.Spec matching the SPEC.md §3.1 contract.
func BuildLuaLaTeXSpec(req RunRequest) proc.Spec {
	synctexFlag := "-synctex=0"
	if req.SyncTeX {
		synctexFlag = "-synctex=1"
	}
	shellFlag := "-no-shell-escape"
	if req.ShellEscape {
		shellFlag = "-shell-escape"
	}

	args := []string{
		"-interaction=nonstopmode",
		"-halt-on-error",
		"-file-line-error",
		"-recorder",
		"-output-directory=" + req.Workspace.CacheDir,
		synctexFlag,
		shellFlag,
		"-jobname=" + req.Workspace.Jobname,
		req.Workspace.EntryRel,
	}

	env := buildIsolatedTeXEnv(req.BaseEnv, req.Workspace, req.Toolchain, req.FontDirs)

	return proc.Spec{
		Path:   req.Toolchain.LuaLaTeXPath,
		Args:   args,
		Dir:    req.Workspace.ProjectRoot,
		Env:    env,
		Stdout: req.Stdout,
		Stderr: req.Stderr,
	}
}

func buildIsolatedTeXEnv(baseEnv []string, ws Workspace, tc bootstrap.Toolchain, fontDirs []string) []string {
	if baseEnv == nil {
		baseEnv = os.Environ()
	}

	sep := string(os.PathListSeparator)
	searchPath := ws.ProjectRoot + "//" + sep + ws.CacheDir + sep

	overrides := map[string]string{
		"max_print_line":  "10000",
		"error_line":      "254",
		"half_error_line": "238",
		"TEXMFOUTPUT":     ws.CacheDir,
		"TEXINPUTS":       searchPath,
		"BIBINPUTS":       searchPath,
		"BSTINPUTS":       searchPath,
		"LUAINPUTS":       searchPath,
	}
	if tc.TexmfVarDir != "" {
		overrides["TEXMFVAR"] = tc.TexmfVarDir
	}

	prepends := make(map[string][]string)
	if tc.BinDir != "" {
		prepends["PATH"] = []string{tc.BinDir}
	}

	if len(fontDirs) > 0 {
		resolvedFonts := make([]string, 0, len(fontDirs))
		for _, fd := range fontDirs {
			fd = strings.TrimSpace(fd)
			if fd == "" {
				continue
			}
			if !filepath.IsAbs(fd) {
				fd = filepath.Join(ws.ProjectRoot, fd)
			}
			resolvedFonts = append(resolvedFonts, filepath.Clean(fd))
		}
		if len(resolvedFonts) > 0 {
			prepends["OSFONTDIR"] = resolvedFonts
		}
	}

	return mergeEnv(baseEnv, overrides, prepends)
}

func mergeEnv(base []string, overrides map[string]string, prepends map[string][]string) []string {
	sep := string(os.PathListSeparator)
	out := make([]string, 0, len(base)+len(overrides)+len(prepends))
	seen := make(map[string]bool)

	// Map uppercase key -> canonical key for case-insensitive Windows PATH merging.
	upperOverride := make(map[string]string, len(overrides))
	for k := range overrides {
		upperOverride[strings.ToUpper(k)] = k
	}
	upperPrepend := make(map[string]string, len(prepends))
	for k := range prepends {
		upperPrepend[strings.ToUpper(k)] = k
	}

	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		uk := strings.ToUpper(k)
		if canon, hit := upperOverride[uk]; hit {
			seen[canon] = true
			out = append(out, canon+"="+overrides[canon])
			continue
		}
		if canon, hit := upperPrepend[uk]; hit {
			seen[canon] = true
			prefix := strings.Join(prepends[canon], sep)
			if v != "" {
				out = append(out, k+"="+prefix+sep+v)
			} else {
				out = append(out, k+"="+prefix)
			}
			continue
		}
		out = append(out, kv)
	}

	// Emit overrides and prepends that were absent from base in sorted order.
	var missingKeys []string
	for k := range overrides {
		if !seen[k] {
			missingKeys = append(missingKeys, k)
		}
	}
	for k := range prepends {
		if !seen[k] {
			missingKeys = append(missingKeys, k)
		}
	}
	sort.Strings(missingKeys)
	for _, k := range missingKeys {
		if val, ok := overrides[k]; ok {
			out = append(out, k+"="+val)
		} else if list, ok := prepends[k]; ok {
			out = append(out, k+"="+strings.Join(list, sep))
		}
	}
	return out
}
