package resolver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

// Options configures a 3-tier package/font/binary Resolver for a build session.
type Options struct {
	ProjectRoot    string
	CachePath      string
	Runner         proc.Runner
	Offline        bool
	Frozen         bool
	NoLock         bool
	ExtraPackages  []string
	TinyTeXVersion string
	Repository     string
	Now            func() time.Time
	Getenv         func(string) string
}

// Resolver implements engine.ResourceResolver with 3-tier lookup, per-build
// deduplication, font DB updates, and recto.lock synchronization.
type Resolver struct {
	opts             Options
	cache            *SearchCache
	cacheLoaded      bool
	fontUpdated      bool
	attemptedTargets map[string]bool
	attemptedPkgs    map[string]bool
}

// New constructs a Resolver for a single build or CLI pkg operation.
func New(opts Options) *Resolver {
	if opts.Runner == nil {
		opts.Runner = proc.NewOSRunner()
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	return &Resolver{
		opts:             opts,
		cache:            NewSearchCache(opts.CachePath, opts.Now),
		attemptedTargets: make(map[string]bool),
		attemptedPkgs:    make(map[string]bool),
	}
}

// FontUpdated reports whether luaotfload-tool was refreshed during this session.
func (r *Resolver) FontUpdated() bool {
	return r.fontUpdated
}

func (r *Resolver) isOffline() bool {
	return r.opts.Offline || r.opts.Getenv("RECTO_OFFLINE") == "1"
}

func (r *Resolver) lockfilePath() string {
	if r.opts.ProjectRoot == "" {
		return ""
	}
	return filepath.Join(r.opts.ProjectRoot, config.LockfileFilename)
}

func (r *Resolver) ensureCacheLoaded() {
	if r.cacheLoaded {
		return
	}
	_ = r.cache.Load()
	r.cacheLoaded = true
}

// SyncLockfile performs a single batched install for any packages declared in
// recto.lock (and [packages].extra) that are not yet installed in tc.
func (r *Resolver) SyncLockfile(ctx context.Context, tc bootstrap.Toolchain) ([]string, error) {
	lockPath := r.lockfilePath()
	var lf manifest.Lockfile
	var hasLock bool
	if lockPath != "" {
		var err error
		lf, hasLock, err = config.LoadLockfile(lockPath)
		if err != nil {
			return nil, err
		}
	}

	required := make(map[string]bool)
	var fontNeeded bool
	for _, pkg := range lf.Packages {
		required[pkg.Name] = pkg.Font
		if pkg.Font {
			fontNeeded = true
		}
	}
	if !r.opts.Frozen {
		for _, extra := range r.opts.ExtraPackages {
			extra = strings.TrimSpace(extra)
			if extra != "" {
				if _, ok := required[extra]; !ok {
					required[extra] = false
				}
			}
		}
	} else if !hasLock && len(r.opts.ExtraPackages) > 0 {
		return nil, fmt.Errorf("%w: --frozen requires recto.lock", manifest.ErrFrozenLockfile)
	}

	if len(required) == 0 {
		return nil, nil
	}

	inst := NewInstaller(r.opts.Runner, tc)
	installedMap, err := inst.ListInstalled(ctx)
	if err != nil {
		return nil, err
	}

	var missing []string
	for pkg := range required {
		if !installedMap[pkg] {
			missing = append(missing, pkg)
		}
	}
	sort.Strings(missing)
	if len(missing) == 0 {
		return nil, nil
	}

	if r.isOffline() {
		return nil, fmt.Errorf("%w: missing packages [%s]; run `recto pkg sync` when online",
			manifest.ErrOffline, strings.Join(missing, ", "))
	}

	installedMeta, fontUpd, err := inst.Install(ctx, missing, fontNeeded)
	if err != nil {
		return nil, err
	}
	if fontUpd {
		r.fontUpdated = true
	}
	names := make([]string, len(installedMeta))
	for i, m := range installedMeta {
		names[i] = m.Name
	}
	return names, nil
}

// ResolveMissing resolves missing TeX files, fonts, or binaries through Tier 1
// (builtin_map.json), Tier 2 (pkg-index.json), and Tier 3 (`tlmgr search`),
// installs them in one batch, updates recto.lock, and signals pass retry.
func (r *Resolver) ResolveMissing(
	ctx context.Context,
	tc bootstrap.Toolchain,
	missing []texlog.MissingResource,
) (installed []string, retry bool, err error) {
	if len(missing) == 0 {
		return nil, false, nil
	}
	r.ensureCacheLoaded()
	inst := NewInstaller(r.opts.Runner, tc)

	var lf manifest.Lockfile
	var hasLock bool
	if lockPath := r.lockfilePath(); lockPath != "" {
		lf, hasLock, err = config.LoadLockfile(lockPath)
		if err != nil {
			return nil, false, err
		}
	}
	lockedSet := make(map[string]bool, len(lf.Packages))
	for _, p := range lf.Packages {
		lockedSet[p.Name] = true
	}

	type pendingInstall struct {
		pkg    string
		reason string
		font   bool
	}
	var toInstall []pendingInstall
	queuedPkgs := make(map[string]bool)
	anyFont := false
	cacheDirty := false

	for _, m := range missing {
		target := strings.TrimSpace(m.Target)
		if target == "" {
			continue
		}
		targetKey := string(m.Kind) + ":" + target
		if r.attemptedTargets[targetKey] {
			continue
		}
		r.attemptedTargets[targetKey] = true

		res, ok := r.lookupThreeTier(ctx, inst, targetKey, m.Kind, target, &cacheDirty)
		if !ok {
			if cacheDirty {
				_ = r.cache.Save()
			}
			if r.isOffline() {
				return nil, false, fmt.Errorf("%w: cannot resolve %q in offline mode", manifest.ErrOffline, target)
			}
			return nil, false, fmt.Errorf("%w: could not find TeX Live package for %q; check spelling or local relative path",
				manifest.ErrUnresolvablePkg, target)
		}

		if r.opts.Frozen && (!hasLock || !lockedSet[res.Package]) {
			return nil, false, fmt.Errorf("%w: package %q (for %q) is absent from recto.lock",
				manifest.ErrFrozenLockfile, res.Package, target)
		}
		if r.isOffline() {
			return nil, false, fmt.Errorf("%w: %q requires package %q; run `recto pkg install %s` when online",
				manifest.ErrOffline, target, res.Package, res.Package)
		}

		if r.attemptedPkgs[res.Package] || queuedPkgs[res.Package] {
			continue
		}
		r.attemptedPkgs[res.Package] = true
		queuedPkgs[res.Package] = true

		reason := target
		if m.Kind == texlog.MissingFont {
			reason = "font:" + target
		}
		if res.Font {
			anyFont = true
		}
		toInstall = append(toInstall, pendingInstall{
			pkg:    res.Package,
			reason: reason,
			font:   res.Font,
		})
	}

	if cacheDirty {
		_ = r.cache.Save()
	}

	if len(toInstall) == 0 {
		return nil, false, nil
	}

	pkgNames := make([]string, len(toInstall))
	reasonByPkg := make(map[string]pendingInstall, len(toInstall))
	for i, item := range toInstall {
		pkgNames[i] = item.pkg
		reasonByPkg[item.pkg] = item
	}

	installedMeta, fontUpd, err := inst.Install(ctx, pkgNames, anyFont)
	if err != nil {
		return nil, false, err
	}
	if fontUpd {
		r.fontUpdated = true
	}

	if !r.opts.NoLock && r.lockfilePath() != "" {
		if r.opts.TinyTeXVersion != "" {
			lf.TinyTeXVersion = r.opts.TinyTeXVersion
		}
		if r.opts.Repository != "" {
			lf.Repository = r.opts.Repository
		}
		for _, meta := range installedMeta {
			orig := reasonByPkg[meta.Name]
			config.UpsertLockedPackage(&lf, manifest.LockedPackage{
				Name:     meta.Name,
				Revision: meta.Revision,
				Reason:   orig.reason,
				Font:     meta.Font || orig.font,
			})
		}
		if saveErr := config.SaveLockfile(r.lockfilePath(), lf); saveErr != nil {
			return nil, false, saveErr
		}
	}

	for _, meta := range installedMeta {
		installed = append(installed, meta.Name)
	}
	return installed, len(installed) > 0, nil
}

// EnsureBinary resolves and installs a missing auxiliary binary (biber, makeindex).
func (r *Resolver) EnsureBinary(ctx context.Context, tc bootstrap.Toolchain, binary string) error {
	_, _, err := r.ResolveMissing(ctx, tc, []texlog.MissingResource{
		{Kind: texlog.MissingBinary, Target: binary},
	})
	return err
}

func (r *Resolver) lookupThreeTier(
	ctx context.Context,
	inst *Installer,
	targetKey string,
	kind texlog.MissingKind,
	target string,
	cacheDirty *bool,
) (Resolution, bool) {
	if res, ok := LookupBuiltin(kind, target); ok {
		return res, true
	}
	if res, ok := r.cache.Get(targetKey); ok {
		return res, true
	}
	if r.isOffline() {
		return Resolution{}, false
	}
	tlmgrPath, err := inst.TlmgrPath()
	if err != nil {
		return Resolution{}, false
	}
	res, ok, searchErr := SearchGlobal(ctx, r.opts.Runner, tlmgrPath, inst.ToolchainEnv(), kind, target)
	if searchErr != nil || !ok {
		return Resolution{}, false
	}
	r.cache.Put(targetKey, res.Package, res.Font)
	*cacheDirty = true
	return res, true
}
