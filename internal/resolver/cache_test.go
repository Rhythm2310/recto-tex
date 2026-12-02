package resolver_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestBuiltinMapHasAtLeast250EntriesAndMapsCommonRenamesAndFonts(t *testing.T) {
	if count := resolver.BuiltinCount(); count < 250 {
		t.Fatalf("BuiltinCount() = %d, want >= 250", count)
	}

	cases := []struct {
		kind     texlog.MissingKind
		target   string
		wantPkg  string
		wantFont bool
	}{
		{texlog.MissingFile, "tikz.sty", "pgf", false},
		{texlog.MissingFile, "scrartcl.cls", "koma-script", false},
		{texlog.MissingFile, "t2aenc.def", "cyrillic", false},
		{texlog.MissingFile, "luacode.sty", "luacode", false},
		{texlog.MissingFile, "unicode-math.sty", "unicode-math", false},
		{texlog.MissingFont, "Libertinus Serif", "libertinus-fonts", true},
		{texlog.MissingFont, "ebgaramond", "ebgaramond", true},
		{texlog.MissingFont, "Fira Sans", "fira", true},
		{texlog.MissingFont, "IBM Plex Sans", "plex", true},
		{texlog.MissingBinary, "biber", "biber", false},
	}

	for _, tc := range cases {
		entry, ok := resolver.LookupBuiltin(tc.kind, tc.target)
		if !ok {
			t.Fatalf("LookupBuiltin(%s, %q) missed", tc.kind, tc.target)
		}
		if entry.Package != tc.wantPkg || entry.Font != tc.wantFont {
			t.Fatalf("LookupBuiltin(%s, %q) = %+v, want pkg=%q font=%v", tc.kind, tc.target, entry, tc.wantPkg, tc.wantFont)
		}
	}
}

func TestSearchCachePersistenceAnd14DayTTLExpiration(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cachePath := filepath.Join(t.TempDir(), "cache", "pkg-index.json")

	c := resolver.NewSearchCache(cachePath, func() time.Time { return now })
	c.Put("file:fancyhdr.sty", "fancyhdr", false)
	c.Put("font:MyFont", "myfont-otf", true)
	if err := c.Save(); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

	// Reload within TTL -> hit
	c2 := resolver.NewSearchCache(cachePath, func() time.Time { return now.Add(13 * 24 * time.Hour) })
	if err := c2.Load(); err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	got, ok := c2.Get("font:MyFont")
	if !ok || got.Package != "myfont-otf" || !got.Font {
		t.Fatalf("expected cache hit within 14d TTL, got (%+v, %v)", got, ok)
	}

	// Reload after 14 days -> expired miss
	c3 := resolver.NewSearchCache(cachePath, func() time.Time { return now.Add(15 * 24 * time.Hour) })
	if err := c3.Load(); err != nil {
		t.Fatalf("Load() expired error: %v", err)
	}
	if _, ok := c3.Get("font:MyFont"); ok {
		t.Fatal("expected cache miss after 14-day TTL expiry")
	}

	// Corrupted cache recovers gracefully without failing
	if err := os.WriteFile(cachePath, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c3.Load(); err != nil {
		t.Fatalf("expected corrupted cache load to recover cleanly, got %v", err)
	}
}
