<div align="center">

```text
   ◗  r e c t o
```

### **LuaLaTeX power. Tectonic simplicity.**

A zero-configuration, single-binary CLI written in Go that pairs the full modern typesetting engine of **TinyTeX `lualatex`** with **auto-package & font resolution**, **deterministic multi-pass builds**, **spotless workspaces**, and **Rust-style error diagnostics**.

[![CI](https://img.shields.io/github/actions/workflow/status/Rhythm2310/recto-tex/ci.yml?label=CI&style=flat-square)](https://github.com/Rhythm2310/recto-tex/actions)
[![Release](https://img.shields.io/github/v/release/Rhythm2310/recto-tex?style=flat-square)](https://github.com/Rhythm2310/recto-tex/releases)
[![Go Version](https://img.shields.io/badge/Go-1.23%2B-00ADD8?style=flat-square)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT-blue?style=flat-square)](LICENSE)

</div>

---

## Why Recto?

Modern LaTeX authors have been stuck with an uncomfortable trade-off:
* **Full TeX Live + `latexmk`** gives you the full LuaLaTeX ecosystem—but demands a 5 GB install, clutters your folders with `.aux`/`.fls`/`.bcf` files, and dumps 800-line 1980s logs when you miss a brace.
* **Tectonic** nailed the developer experience—but runs a customized XeTeX fork without LuaLaTeX (`\directlua`, `luacode`, modern `microtype` font expansion, Lua-powered TikZ graph drawing, or standard `tlmgr` packages).

**Recto bridges both worlds.** Drop one static Go binary onto macOS, Linux, or Windows and run `recto build`. On first run, Recto silently provisions an isolated TinyTeX `lualatex` runtime, auto-installs missing CTAN packages and OpenType fonts on demand, pins them in `recto.lock`, runs the exact number of passes (plus `biber`, `bibtex`, or `makeindex`), hides all intermediate files inside `.recto/cache/`, and hands you a clean PDF.

### Zero Noise on Success

```console
$ recto build thesis.tex
↓ Installed pgf, siunitx, libertinus-fonts (updated font index)
✓ Built thesis.pdf (42 pages, 3 passes, 6.41s)
```

### Surgical Precision on Failure

```text
error[E0101]: undefined control sequence `\textblod`
  ┌─ chapters/introduction.tex:24:18
  │
22 │ Modern typesetting demands both typographic rigor and
23 │ effortless reproducibility across platforms.
24 │ In particular, \textblod{micro-typography} elevates readability
  │                ^^^^^^^^^ unknown command
25 │ when paired with native OpenType font shaping.
  │
  = note: LuaLaTeX encountered a macro that is neither built-in nor defined by any loaded package.
  = help: did you mean `\textbf`?
```

---

## Comparison

| Feature | **`recto`** | **`latexmk`** | **Tectonic** | **Raw TinyTeX** |
| :--- | :---: | :---: | :---: | :---: |
| **Native LuaLaTeX Engine (`\directlua`, `luaotfload`)** | Yes | Yes | No (XeTeX fork) | Yes |
| **Zero-Config Isolated Auto-Bootstrap** | Yes (~55 MB) | No (manual TeX Live) | Yes | Manual script |
| **Auto-Install Missing CTAN Packages** | Yes (`tlmgr`) | No | Yes (bundle) | Only via R pkg |
| **Auto-Install OpenType Fonts + Refresh Font DB** | Yes (`luaotfload`) | No | Partial | Manual |
| **Clean Project Directory (Hidden Cache)** | Always | Manual flags | Yes | No |
| **Deterministic SHA-256 Multi-Pass & Cycle Detection** | Yes | Heuristic | Yes | Basic loop |
| **Automatic `biber` / `bibtex` / `makeindex`** | Yes | Yes (config) | `bibtex` only* | Partial |
| **Rust / Clang-Style Source Diagnostics** | Yes | Raw TeX logs | Minimal | Raw TeX logs |
| **Reproducible Project Lockfile (`recto.lock`)** | Yes | No | Bundle URL | No |
| **Built-In Sub-Second `watch` Mode** | Yes | Polling (`-pvc`) | Watch plugin | No |
| **Single Static Binary (No Perl Required to Run CLI)** | Yes (Go) | Requires Perl | Yes (Rust) | Shell/R scripts |

*\*Tectonic's built-in bibliography support focuses on BibTeX rather than native `biblatex` + `biber` workflows.*

---

## Installation

### macOS & Linux (Homebrew)
```sh
brew install Rhythm2310/tap/recto
```

### Windows (Scoop)
```powershell
scoop bucket add recto https://github.com/Rhythm2310/scoop-bucket
scoop install recto
```

### Go Install (Go 1.23+)
```sh
go install github.com/Rhythm2310/recto-tex/cmd/recto@latest
```

### Pre-Built Static Binaries
Download standalone archives (`linux`, `darwin`, `windows` across `amd64` and `arm64`) with SHA-256 checksums from the [GitHub Releases](https://github.com/Rhythm2310/recto-tex/releases) page.

---

## Quickstart

### 1. Scaffold a Modern LuaLaTeX Project
```sh
recto init my-paper
cd my-paper
```
Creates `main.tex`, `references.bib`, `recto.toml`, `.gitignore`, and `.vscode/settings.json`. Available templates: `--template article|report|thesis|beamer`.

### 2. Build Once
```sh
recto build
```
* Automatically bootstraps an isolated TinyTeX `lualatex` installation on first run (never touches your global `$PATH`).
* Automatically installs missing `.sty`/`.cls` packages and OpenType fonts, refreshing `luaotfload`.
* Automatically detects and runs `biber`, `bibtex`, and `makeindex`.
* Keeps all `.aux`, `.log`, `.bcf`, and `.fls` files hidden inside `.recto/cache/`.
* Atomically writes `main.pdf` (and `main.synctex.gz` for PDF-to-source jumping).

### 3. Live Incremental Watch Mode
```sh
recto watch
```
Watches your project tree and every `\input` / `.bib` dependency recorded in `.fls`, cancels stale in-flight builds immediately on rapid saves, and reuses warm cache state for fast single-pass rebuilds.

### 4. Everyday Commands
```sh
recto build main.tex --strict         # Surface Overfull/Underfull box warnings & fail on warnings
recto build main.tex --shell-escape   # Enable \write18 (for minted, svg, etc.)
recto build main.tex --offline        # Zero network calls (fail fast if a package is missing)
recto build main.tex --frozen         # Enforce recto.lock strictly (ideal for CI)
recto build main.tex --json           # Machine-readable build & diagnostic report
recto doctor                          # Verify TinyTeX, fonts, tlmgr, and cache health
recto doctor --fix                    # Rebuild font DB and clean broken staging dirs
recto pkg install tikz-cd booktabs    # Explicitly install packages and update recto.lock
recto pkg sync                        # Hydrate all packages pinned in recto.lock
recto clean                           # Wipe .recto/cache for the current project
```

---

## Architecture Overview

```text
  main.tex (+ \input / .bib / fonts)
         │
         ▼
  ┌────────────────────────────────────────────────────────────────┐
  │                        recto (Go CLI)                          │
  │                                                                │
  │  1. Bootstrapper  ──► Isolated TinyTeX (XDG/AppData)           │
  │  2. Workspace     ──► .recto/cache/<hash>/ + subdir mirror     │
  │  3. Engine Loop   ──► lualatex ──► FSM Log Parser              │
  │                         ▲             │                        │
  │                         │             ├─ Missing pkg/font ──►  │
  │                         │             │  tlmgr + luaotfload    │
  │                         │             ├─ .bcf/.aux/.idx ────►  │
  │                         │             │  biber/bibtex/index    │
  │                         └── SHA-256 ◄─┘  + Oscillation Guard   │
  │  4. Promoter      ──► Atomic rename main.pdf + main.synctex.gz │
  └────────────────────────────────────────────────────────────────┘
```

* **Zero Global Side Effects:** Managed TinyTeX lives in `~/.local/share/recto/tinytex` (Linux), `~/Library/Application Support/recto/tinytex` (macOS), or `%LOCALAPPDATA%\recto\tinytex` (Windows). Prefer your existing TeX Live? Pass `--use-system-tex` or set `mode = "system"` in `recto.toml`.
* **Safe Process Supervision:** Pressing `Ctrl+C` (or saving a new edit in `watch` mode) terminates the entire `lualatex`/`biber`/`tlmgr` process tree immediately—using POSIX process groups on Linux/macOS and Windows Job Objects on Windows.

---

## Configuration (`recto.toml`) & Reproducible CI (`recto.lock`)

`recto.toml` is completely optional—zero-config works out of the box—but gives teams deterministic control:

```toml
schema = 1

[project]
entry = "main.tex"
output_dir = "."

[build]
synctex = true
shell_escape = false
strict = false
max_passes = 6

[toolchain]
mode = "managed"           # "managed" | "auto" | "system"
tinytex_version = "v2026.12"

[fonts]
dirs = ["./fonts"]         # Project-local .otf/.ttf fonts discovered automatically

[packages]
extra = ["microtype", "booktabs"]
```

Whenever Recto auto-installs packages, it records exact TeX Live revisions in **`recto.lock`**. Commit `recto.lock` to Git and build deterministically in GitHub Actions:

```yaml
- name: Build paper PDF
  run: |
    recto pkg sync
    recto build --frozen --strict
```

---

## IDE Integration

### VS Code / Antigravity + LaTeX Workshop

`recto init` creates this automatically, or drop it into `.vscode/settings.json`:

```json
{
  "latex-workshop.latex.tools": [
    {
      "name": "recto",
      "command": "recto",
      "args": [
        "build",
        "--synctex",
        "--no-color",
        "%DOC%.tex"
      ]
    }
  ],
  "latex-workshop.latex.recipes": [
    {
      "name": "Recto (LuaLaTeX)",
      "tools": ["recto"]
    }
  ],
  "latex-workshop.latex.recipe.default": "Recto (LuaLaTeX)",
  "latex-workshop.latex.autoClean.run": "never",
  "latex-workshop.view.pdf.viewer": "tab",
  "latex-workshop.synctex.afterBuild.enabled": false
}
```

* **Forward & Inverse SyncTeX** works out of the box because Recto promotes `<jobname>.synctex.gz` alongside `<jobname>.pdf`.
* **AI-Native Editors (Antigravity / Cursor / Claude Code):** Use `recto build --json` or default error cards so agents receive exact `file:line:col` errors and `help:` fixes instead of burning context tokens on raw TeX transcripts.

### Neovim (`TexLab`)

Configure `texlab` in your LSP setup to use `recto` as the build executable:

```lua
require("lspconfig").texlab.setup({
  settings = {
    texlab = {
      build = {
        executable = "recto",
        args = { "build", "--synctex", "%f" },
        onSave = true,
      },
    },
  },
})
```

---

## Contributing & Specification

Recto is engineered for clarity and autonomous/human collaboration alike:
* Read [`SPEC.md`](SPEC.md) for the complete architecture, FSM parser design, and file schemas.
* Read [`AGENTS.md`](AGENTS.md) for milestone ordering, coding guardrails, and Definition of Done checks.

```sh
git clone https://github.com/Rhythm2310/recto-tex.git
cd recto-tex
go test -race ./...
go build ./cmd/recto
```

## License

Released under the [MIT License](LICENSE).
