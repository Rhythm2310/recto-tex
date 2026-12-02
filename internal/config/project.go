package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

const (
	ProjectConfigFilename = "recto.toml"
	LockfileFilename      = "recto.lock"
)

// LoadOptions configures project root discovery and recto.toml loading.
type LoadOptions struct {
	WorkDir    string
	ConfigPath string
}

// LoadedProject holds the resolved project root, config path, and decoded config.
type LoadedProject struct {
	Root       string
	ConfigPath string
	HasConfig  bool
	Config     manifest.ProjectConfig
}

// DiscoverProjectRoot walks upward from startDir looking for recto.toml or recto.lock.
// If neither is found, it returns the cleaned absolute startDir.
func DiscoverProjectRoot(startDir string) (string, error) {
	if startDir == "" {
		var err error
		startDir, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("config: resolve working directory: %w", err)
		}
	}
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return "", fmt.Errorf("config: resolve absolute path %s: %w", startDir, err)
	}

	cur := abs
	for {
		if fileExists(filepath.Join(cur, ProjectConfigFilename)) || fileExists(filepath.Join(cur, LockfileFilename)) {
			return cur, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		cur = parent
	}
}

// LoadProject discovers the project root and loads recto.toml (or defaults if absent).
func LoadProject(opts LoadOptions) (LoadedProject, error) {
	workDir := opts.WorkDir
	if workDir == "" {
		var err error
		workDir, err = os.Getwd()
		if err != nil {
			return LoadedProject{}, fmt.Errorf("config: get working directory: %w", err)
		}
	}

	cfg := manifest.DefaultProjectConfig()

	if opts.ConfigPath != "" {
		absCfg, err := filepath.Abs(opts.ConfigPath)
		if err != nil {
			return LoadedProject{}, manifest.WrapCode(manifest.ErrInvalidConfig, fmt.Sprintf("resolve config path %s", opts.ConfigPath), err)
		}
		if err := decodeProjectTOML(absCfg, &cfg); err != nil {
			return LoadedProject{}, err
		}
		if err := cfg.Validate(); err != nil {
			return LoadedProject{}, err
		}
		root := filepath.Dir(absCfg)
		return LoadedProject{
			Root:       root,
			ConfigPath: absCfg,
			HasConfig:  true,
			Config:     cfg,
		}, nil
	}

	root, err := DiscoverProjectRoot(workDir)
	if err != nil {
		return LoadedProject{}, err
	}

	cfgPath := filepath.Join(root, ProjectConfigFilename)
	if !fileExists(cfgPath) {
		return LoadedProject{
			Root:       root,
			ConfigPath: cfgPath,
			HasConfig:  false,
			Config:     cfg,
		}, nil
	}

	if err := decodeProjectTOML(cfgPath, &cfg); err != nil {
		return LoadedProject{}, err
	}
	if err := cfg.Validate(); err != nil {
		return LoadedProject{}, err
	}

	return LoadedProject{
		Root:       root,
		ConfigPath: cfgPath,
		HasConfig:  true,
		Config:     cfg,
	}, nil
}

func decodeProjectTOML(path string, dst *manifest.ProjectConfig) error {
	// #nosec G304 -- reads explicit or discovered recto.toml path.
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return manifest.WrapCode(manifest.ErrInvalidConfig, fmt.Sprintf("read config %s", path), err)
	}
	md, err := toml.Decode(string(data), dst)
	if err != nil {
		return manifest.WrapCode(manifest.ErrInvalidConfig, fmt.Sprintf("parse %s", path), err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return fmt.Errorf("%w: unknown config key(s) in %s: %s", manifest.ErrInvalidConfig, path, strings.Join(keys, ", "))
	}
	return nil
}

// SaveProject validates and atomically writes cfg to path in TOML format.
func SaveProject(path string, cfg manifest.ProjectConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	if err := enc.Encode(cfg); err != nil {
		return fmt.Errorf("config: encode recto.toml: %w", err)
	}
	return writeFileAtomic(path, buf.Bytes(), 0o644)
}

// ResolveEntry resolves the target .tex entry file following SPEC.md §6.2:
//  1. explicit positional argument (relative to workDir)
//  2. [project].entry from recto.toml (relative to projectRoot)
//  3. unique *.tex file in workDir containing \documentclass
func ResolveEntry(projectRoot, workDir, explicitArg string, cfg manifest.ProjectConfig) (string, error) {
	if explicitArg != "" {
		candidate := resolveRelative(workDir, explicitArg)
		if !fileExists(candidate) {
			return "", fmt.Errorf("%w: %s", manifest.ErrEntryNotFound, candidate)
		}
		return candidate, nil
	}

	if strings.TrimSpace(cfg.Project.Entry) != "" {
		candidate := resolveRelative(projectRoot, cfg.Project.Entry)
		if !fileExists(candidate) {
			return "", fmt.Errorf("%w: configured entry %s does not exist", manifest.ErrEntryNotFound, candidate)
		}
		return candidate, nil
	}

	entries, err := os.ReadDir(workDir)
	if err != nil {
		return "", manifest.WrapCode(manifest.ErrEntryNotFound, fmt.Sprintf("scan directory %s", workDir), err)
	}

	var candidates []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".tex") {
			continue
		}
		full := filepath.Join(workDir, entry.Name())
		// #nosec G304 -- reads .tex candidate in the resolved project working directory.
		content, err := os.ReadFile(filepath.Clean(full))
		if err != nil {
			continue
		}
		if strings.Contains(string(content), `\documentclass`) {
			candidates = append(candidates, entry.Name())
		}
	}
	sort.Strings(candidates)

	switch len(candidates) {
	case 0:
		return "", fmt.Errorf("%w: no .tex file with \\documentclass found in %s", manifest.ErrEntryNotFound, workDir)
	case 1:
		return filepath.Join(workDir, candidates[0]), nil
	default:
		return "", fmt.Errorf("%w: multiple entry candidates found (%s); specify one explicitly or set [project].entry", manifest.ErrEntryNotFound, strings.Join(candidates, ", "))
	}
}

func resolveRelative(base, target string) string {
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	return filepath.Join(base, target)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("config: create directory %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".recto-tmp-*")
	if err != nil {
		return fmt.Errorf("config: create temp file for %s: %w", path, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: write temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Chmod(perm); err != nil && !errors.Is(err, os.ErrPermission) {
		_ = tmp.Close()
		return fmt.Errorf("config: chmod temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: sync temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: close temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("config: rename %s to %s: %w", tmpPath, path, err)
	}
	cleanup = false
	return nil
}
