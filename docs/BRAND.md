## Phase 1: Product Identity & Branding

### 1. Core Identity
* **Product Name:** **Recto**
* **CLI Binary:** `recto`
* **Etymology & Symbolism:** In fine presswork and bookmaking, the *recto* is the illuminated front-facing page of a printed leaf—the spotless finished work revealed to the reader while every draft pass and mechanical trace stays hidden behind the fold. Paired with Lua's lunar heritage (*lua* = moon), `recto` stands for clean, modern presswork powered by `lualatex`.
* **Tagline:** **LuaLaTeX power. Tectonic simplicity.**
* **Mark / Glyph:** `◗` (Half-lit lunar crescent / front-facing leaf; ASCII fallback: `>`)

### 2. Visual ASCII / ANSI Terminal Aesthetic

#### Adaptive Color Palette ("Pressroom Lunar")
All styling uses `lipgloss.AdaptiveColor` and degrades gracefully across TrueColor (24-bit), ANSI-256, ANSI-16, and plain text (`NO_COLOR`, `RECTO_NO_COLOR`, `TERM=dumb`, or non-TTY stdout/stderr).

| Semantic Token | Dark Terminal (Hex) | Light Terminal (Hex) | ANSI-16 Fallback | Usage |
| :--- | :--- | :--- | :--- | :--- |
| `LunarAccent` | `#8EA8FF` | `#3B5BDB` | Bright Blue (`12`) | Brand mark `◗`, active spinner, file headers, line gutter |
| `InkSuccess` | `#63E6BE` | `#0CA678` | Green (`2`) | `✓` build complete, doctor checks passed, installed pkgs |
| `AmberWarn` | `#FFD43B` | `#E67700` | Yellow (`3`) | `⚠` actionable warnings, oscillation hints, deprecation |
| `VermilionErr` | `#FF6B6B` | `#C92A2A` | Red (`1`) | `✗` error headers, caret pointers `^^^`, fatal stops |
| `HintCyan` | `#66D9E8` | `#0B7285` | Cyan (`6`) | `help:` hints, suggested fixes, package install actions |
| `GraphiteMute` | `#868E96` | `#6C757D` | Bright Black (`8`) | Timestamps, pass numbers, line numbers, dim borders |
| `PaperBold` | `#F8F9FA` | `#212529` | Bold Default | Primary filenames, emphasized error titles |

#### Spinner & Live Progress Aesthetic
* **TTY Mode (Interactive):** Single-line self-erasing progress bar/spinner using sleek Braille orbital frames (`⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏`, ASCII fallback `| / - \`) prefixed with the `◗` mark. Each phase updates in place without scrolling history; on completion, the transient spinner line clears cleanly and is replaced by one permanent summary line.
  ```text
  ⠋ recto · pass 2/6 · resolving bibliography (biber) · 0.8s
  ```
  On bootstrap download:
  ```text
  ◗ Downloading TinyTeX v2026.12 (linux/arm64)  ━━━━━━━━━━━╸━━━━━━━  61%  31.0 / 50.4 MB  14.2 MB/s
  ```
* **Non-TTY / CI Mode:** Zero ANSI escape sequences, zero `\r` carriage returns, concise timestamped structured lines only on state transitions.

#### Success Output Layout (Zero Noise)
```text
✓ Built thesis.pdf (42 pages, 3 passes, 1.94s)
```
When packages are auto-resolved during a build:
```text
↓ Installed pgf, siunitx, libertinus-fonts (updated font index)
✓ Built thesis.pdf (42 pages, 3 passes, 6.41s)
```

#### Diagnostic Error Card Layout (Rust / Clang Style)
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

### 3. Brand Voice & UX Philosophy
1. **Zero Noise on Success:** TeX emits thousands of lines of banner versions, box metrics, and file paths. Users want a PDF, not an archaeology log. A clean build prints exactly one line.
2. **Surgical Precision on Failure:** Never dump raw TeX logs by default. Translate TeX's 1980s diagnostics into exact `file:line:col` source snippets with plain-English root causes and concrete next steps.
3. **Invisible Complexity:** Bootstrapping TinyTeX, isolating `.aux`/`.fls` clutter, mirroring subdirectories, orchestrating `biber`/`bibtex`/`makeindex`, fetching missing CTAN packages, refreshing `luaotfload`'s font cache, and atomically swapping the finished PDF happen transparently.
4. **Honest & Reproducible:** Never mutate the user's global `$PATH` or system TeX installation silently. Pin every resolved dependency in `recto.lock` so a paper built on macOS ARM64 compiles identically in Linux CI six months later.
