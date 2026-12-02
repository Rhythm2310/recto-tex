# Recto — Production Engineering Specification (`SPEC.md`)

**Version:** 1.0.0-spec  
**Status:** Definitive Architectural Blueprint  
**Target Language:** Go 1.23+ (`go 1.24` module baseline; CI verified on Go 1.24 & Go 1.26)  
**Module Path:** `github.com/Rhythm2310/recto-tex`  
**Binary Name:** `recto`  
**Build Constraint:** Pure Go, `CGO_ENABLED=0` across all supported OS/Arch targets.

---

## 1. System Architecture & Package Layout

### 1.1 Dependency Budget Policy
Recto follows a **Go standard library first** philosophy. External dependencies are strictly capped to battle-tested, pure-Go libraries where reimplementation would degrade reliability or cross-platform correctness:

| Dependency | Justification |
| :--- | :--- |
| `github.com/spf13/cobra` | POSIX/GNU subcommands, persistent flags, shell completion generation. |
| `github.com/charmbracelet/lipgloss` | Adaptive terminal colors, clean `NO_COLOR`/non-TTY degradation, diagnostic boxes. |
| `github.com/fsnotify/fsnotify` | Cross-platform native file watching (`inotify`, `kqueue`, `ReadDirectoryChangesW`). |
| `github.com/BurntSushi/toml` | Strict, spec-compliant TOML v1.0 decoding/encoding for `recto.toml` and `recto.lock`. |
| `github.com/ulikunitz/xz` | Pure-Go `.tar.xz` decompression for TinyTeX Unix releases without CGO or external `xz` binary. |
| `golang.org/x/sys` | Unix `Setpgid` process groups & Windows Job Objects (`AssignProcessToJobObject`). |
| `golang.org/x/term` | TTY detection and terminal column width queries for diagnostic line wrapping. |

All HTTP streaming, SHA-256 hashing, `.tar`/`.gz`/`.zip` handling, structured logging (`log/slog`), signal handling, and concurrency primitives MUST use the Go standard library.

### 1.2 Directory Tree

```text
recto/
├── .github/
│   └── workflows/
│       ├── ci.yml                     # Lint, race-checked unit & mock integration matrix
│       └── release.yml                # Tag-triggered GoReleaser v2 pipeline
├── .goreleaser.yaml                   # Cross-platform binary, archive & package manager release spec
├── AGENTS.md                          # Autonomous coding agent execution playbook
├── README.md                          # Public documentation & IDE integration guide
├── SPEC.md                            # This engineering specification
├── go.mod
├── go.sum
├── cmd/
│   └── recto/
│       ├── main.go                    # Entrypoint, signal context, exit-code mapping
│       ├── root.go                    # Root cobra command, global flags, UI/logger wiring
│       ├── build.go                   # `recto build`
│       ├── watch.go                   # `recto watch`
│       ├── init.go                    # `recto init`
│       ├── doctor.go                  # `recto doctor`
│       ├── clean.go                   # `recto clean`
│       └── pkg.go                     # `recto pkg [install|remove|list|search|sync|update]`
├── internal/
│   ├── bootstrap/
│   │   ├── bootstrap.go               # Toolchain discovery, managed install orchestration
│   │   ├── platform.go                # OS/Arch/libc (glibc vs musl) detection & asset selection
│   │   ├── manifest.go                # Embedded default TinyTeX release metadata & SHA-256 digests
│   │   ├── download.go                # Streaming HTTPS client with retries, progress & checksum
│   │   ├── extract.go                 # Safe .tar.xz / .tar.gz / .zip extraction (Zip-Slip guarded)
│   │   ├── flock_unix.go              # Exclusive bootstrap file locking (Unix flock)
│   │   ├── flock_windows.go           # Exclusive bootstrap file locking (Windows LockFileEx)
│   │   └── init_tlmgr.go              # Post-install tlmgr options, core LuaLaTeX pkgs, font DB init
│   ├── config/
│   │   ├── paths.go                   # XDG / macOS / Windows data & cache dir resolution
│   │   ├── project.go                 # Project root discovery, recto.toml loading & validation
│   │   └── lockfile.go                # recto.lock reader/writer & reconciliation helpers
│   ├── engine/
│   │   ├── engine.go                  # Multi-pass compilation loop & convergence controller
│   │   ├── workspace.go               # Deterministic cache hashing, subdir skeleton mirroring, atomic PDF promote
│   │   ├── state.go                   # SHA-256 content-addressable aux/toc/out/bbl/bcf/fls tracker + cycle detector
│   │   ├── runner.go                  # lualatex invocation builder & isolated env assembly
│   │   ├── bib.go                     # Automatic biber / bibtex detection & execution
│   │   └── index.go                   # Automatic makeindex detection & execution
│   ├── resolver/
│   │   ├── resolver.go                # Missing file/font/binary detection & retry coordinator
│   │   ├── builtin_map.json           # Embedded curated fast-path map (file/font -> TeX Live pkg)
│   │   ├── cache.go                   # Persistent TTL-bounded local search cache
│   │   ├── search.go                  # `tlmgr search --global --file` runner & disambiguation heuristics
│   │   └── installer.go               # Batched `tlmgr install` & `luaotfload-tool --update` trigger
│   ├── diagnostics/
│   │   ├── catalog.go                 # Error code registry (E0101-E0599), plain-English translations & fix hints
│   │   ├── context.go                 # Source snippet loader (+/-2 lines, UTF-8/tab column alignment)
│   │   ├── renderer.go                # Lipgloss Rust/Clang-style terminal card & JSON formatter
│   │   └── filter.go                  # Noise suppression (box warnings, benign notices, --strict/--verbose)
│   ├── watcher/
│   │   ├── watcher.go                 # Recursive fsnotify manager, dynamic .fls dependency registration
│   │   ├── debounce.go                # Trailing-edge debouncer & ignore-rule matcher
│   │   └── session.go                 # Cancelable build-on-save loop with terminal status updates
│   ├── proc/
│   │   ├── proc.go                    # Cross-platform Command runner interface with context cancellation
│   │   ├── proc_unix.go               # Setpgid + SIGTERM -> WaitDelay -> SIGKILL process-group cleanup
│   │   └── proc_windows.go            # Job Object (KILL_ON_JOB_CLOSE) + taskkill /T /F fallback
│   ├── scaffold/
│   │   ├── scaffold.go                # `recto init` generator
│   │   └── templates/                 # Embedded templates (article, report, thesis, beamer, vscode, gitignore)
│   └── ui/
│       ├── theme.go                   # Adaptive lipgloss styles & NO_COLOR/ASCII fallbacks
│       ├── spinner.go                 # Transient interactive spinner / CI plain status logger
│       └── progress.go                # Streaming byte download progress bar
├── pkg/
│   ├── texlog/
│   │   ├── unwrap.go                  # Pass A: max_print_line & wrapped UTF-8 line reassembler
│   │   ├── filestack.go               # Pass B: Paren-balanced file-include stack tracker
│   │   ├── parser.go                  # Pass C: Finite-state machine log parser
│   │   └── types.go                   # Public Diagnostic, Severity, Span, ParseResult structs
│   └── manifest/
│       └── types.go                   # Public ProjectConfig (recto.toml) & Lockfile (recto.lock) schemas
└── testdata/
    ├── logs/                          # Real-world broken LuaLaTeX/biber/fontspec .log fixtures
    ├── projects/                      # Minimal & multi-file .tex fixture projects
    └── tlmgr/                         # Captured `tlmgr search` & `tlmgr info` output fixtures
```

### 1.3 End-to-End Architecture & Data Flow

```text
                        ┌──────────────────────────┐
                        │   CLI (`cmd/recto`)      │
                        │ build | watch | init ... │
                        └────────────┬─────────────┘
                                     │ context.Context (SIGINT/SIGTERM)
                                     ▼
                    ┌────────────────────────────────┐
                    │   Config & Lockfile Loader     │
                    │  recto.toml  +  recto.lock     │
                    └────────────────┬───────────────┘
                                     ▼
                    ┌────────────────────────────────┐
                    │   Toolchain Bootstrapper       │
                    │  Detect System / Managed TeX   │
                    │  Download + Verify + Extract   │
                    └────────────────┬───────────────┘
                                     ▼
        ┌────────────────────────────────────────────────────────┐
        │             Smart Multi-Pass Engine (`engine`)         │
        │                                                        │
        │  1. Hash project path -> .recto/cache/<hash>/          │
        │  2. Mirror subdir skeleton into cache dir              │
        │  3. Sync locked packages if --frozen / cold cache      │
        │                                                        │
        │     ┌────────────────────────────────────────────┐     │
        │     │              Pass Loop (1..N)              │     │
        │     │                                            │     │
        │     │  Run `lualatex` (via `internal/proc`)      │     │
        │     │       │                                    │     │
        │     │       ▼                                    │     │
        │     │  Parse `.log` (`pkg/texlog` FSM)           │     │
        │     │       │                                    │     │
        │     │       ├─ Missing .sty/.cls/font? ──┐       │     │
        │     │       │                            ▼       │     │
        │     │       │               Auto-Resolver        │     │
        │     │       │            (`tlmgr` + `luaotfload`)│     │
        │     │       │               Update recto.lock    │     │
        │     │       │               Retry Pass ──────────┘     │
        │     │       │                                          │
        │     │       ├─ Fatal TeX/Lua Error? ──► Render Card    │
        │     │       │                                          │
        │     │       ├─ Inspect `.bcf`/`.aux`/`.idx`            │
        │     │       │   └─ Run `biber` / `bibtex` / `makeindex`│
        │     │       │                                          │
        │     │       └─ Compute SHA-256 Digest Vector           │
        │     │           ├─ Stable & no rerun hints? ──► DONE   │
        │     │           ├─ Digest in prior history? ──► CYCLE! │
        │     │           └─ Changed? ──────────────────► Pass+1 │
        │     └────────────────────────────────────────────┘     │
        │                                                        │
        │  4. Atomic rename `.pdf` (+ optional `.synctex.gz`)    │
        └────────────────────────────────────────────────────────┘
                                     │
                                     ▼
                    ┌────────────────────────────────┐
                    │  Diagnostic Renderer (`ui`)    │
                    │  1-line success OR Error Card  │
                    └────────────────────────────────┘
```

### 1.4 Multi-Pass Engine State Machine

```mermaid
stateDiagram-v2
    [*] --> PrepareWorkspace
    PrepareWorkspace --> SyncLockfile : lockfile present & cold
    PrepareWorkspace --> RunLuaLaTeX : ready
    SyncLockfile --> RunLuaLaTeX : pkgs installed
    SyncLockfile --> FailedResolver : offline/install err

    RunLuaLaTeX --> ParseLog
    ParseLog --> ResolveMissing : missing file/font & !offline
    ParseLog --> FailedTeX : fatal TeX/Lua error
    ParseLog --> CheckAuxTools : pass succeeded

    ResolveMissing --> RunLuaLaTeX : pkg installed (retry same pass)
    ResolveMissing --> FailedResolver : unresolved or attempt cap exceeded

    CheckAuxTools --> RunBiber : .bcf changed
    CheckAuxTools --> RunBibTeX : .aux cites/bibdata changed
    CheckAuxTools --> RunMakeIndex : .idx changed
    CheckAuxTools --> EvaluateConvergence : no aux tool needed

    RunBiber --> EvaluateConvergence : ok (mark rerun needed)
    RunBiber --> FailedAuxTool : biber error
    RunBibTeX --> EvaluateConvergence : ok (mark rerun needed)
    RunBibTeX --> FailedAuxTool : bibtex error
    RunMakeIndex --> EvaluateConvergence : ok (mark rerun needed)
    RunMakeIndex --> FailedAuxTool : makeindex error

    EvaluateConvergence --> PromoteArtifacts : hashes stable & !rerunHint
    EvaluateConvergence --> FailedOscillation : state cycle detected or pass > maxPasses
    EvaluateConvergence --> RunLuaLaTeX : hashes changed or rerunHint

    PromoteArtifacts --> [*]
    FailedTeX --> [*]
    FailedResolver --> [*]
    FailedAuxTool --> [*]
    FailedOscillation --> [*]
```

---

## 2. Zero-Config TinyTeX Bootstrapper (`internal/bootstrap`)

### 2.1 Platform, Architecture & Libc Detection (`platform.go`)
The bootstrapper resolves target host triples deterministically from `runtime.GOOS` and `runtime.GOARCH`, plus Linux C-library inspection:

| `GOOS` | `GOARCH` | Libc | Preferred TinyTeX Asset Pattern (`rstudio/tinytex-releases`) | Fallback Pattern | TeX Live `bin/<platform>` Subdir |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `darwin` | `arm64` / `amd64` | n/a | `TinyTeX-1-darwin-<ver>.tar.xz` | `TinyTeX-<ver>.tgz` | `universal-darwin` |
| `linux` | `amd64` | `glibc` | `TinyTeX-1-linux-x86_64-<ver>.tar.xz` | `TinyTeX-1-tar-<ver>.gz` | `x86_64-linux` |
| `linux` | `arm64` | `glibc` | `TinyTeX-1-linux-arm64-<ver>.tar.xz` | `TinyTeX-linux-arm64-<ver>.tar.xz` | `aarch64-linux` |
| `linux` | `amd64` | `musl` | `TinyTeX-1-linuxmusl-x86_64-<ver>.tar.xz` | `TinyTeX-linuxmusl-x86_64-<ver>.tar.xz` | `x86_64-linuxmusl` |
| `windows` | `amd64` | n/a | `TinyTeX-<ver>.zip` | `TinyTeX-1-<ver>.zip` | `windows` (or `win32` legacy) |
| `windows` | `arm64` | n/a | `TinyTeX-<ver>.zip` (runs via Windows Prism x64 emulation) | `TinyTeX-1-<ver>.zip` | `windows` |

* **Musl Detection (Linux only):** Inspect `/lib/ld-musl-*.so.1` existence and/or read `/proc/self/exe` ELF `PT_INTERP` header (or `/etc/alpine-release` as secondary hint) without spawning `ldd`.
* **Windows Archive Policy:** Recto strictly prefers pure-Go `.zip` extraction (`TinyTeX-<ver>.zip`) over executing `.exe` self-extracting archives so zero untrusted third-party installers are executed during bootstrap.
* **Dynamic `bin/` Discovery:** Rather than hardcoding a single platform directory name forever, after extraction Recto scans `<tinytex-root>/bin/*/` for `lualatex` / `lualatex.exe` and `tlmgr` / `tlmgr.bat`, caching the discovered `BinDir` in `<data-dir>/toolchain.json`.

### 2.2 Isolated Installation Paths & Existing TeX Detection
Recto **never modifies system `$PATH`**, **never runs `tlmgr path add`**, and **never writes to global TeX trees** unless explicitly configured.

| OS | Default Data Root (`DataDir`) | Managed TinyTeX Root | Isolated Font/Format Var (`TEXMFVAR`) |
| :--- | :--- | :--- | :--- |
| Linux | `$XDG_DATA_HOME/recto` (default `~/.local/share/recto`) | `<DataDir>/tinytex` | `<DataDir>/texmf-var` |
| macOS | `~/Library/Application Support/recto` | `<DataDir>/tinytex` | `<DataDir>/texmf-var` |
| Windows | `%LOCALAPPDATA%\recto` | `<DataDir>\tinytex` | `<DataDir>\texmf-var` |

#### Toolchain Resolution Precedence (`[toolchain]` in `recto.toml` or CLI flags)
1. **Explicit Override (`RECTO_TEX_ROOT` env var or `--tex-root <dir>`):** Uses the specified TeX Live/TinyTeX root directly.
2. **Managed Mode (Default: `mode = "managed"`):** Uses `<DataDir>/tinytex`. If absent or incomplete (missing sentinel `<DataDir>/tinytex/.recto-ready`), automatically bootstraps TinyTeX on first run.
3. **Auto Mode (`mode = "auto"`):** Checks managed TinyTeX first; if absent, checks existing user-writable TinyTeX (`~/.TinyTeX`, `~/Library/TinyTeX`, `%APPDATA%\TinyTeX`), then checks `lualatex` on `$PATH`. If a read-only system TeX Live (e.g., `/usr/local/texlive` or distro apt package) is selected, auto-package installation is marked `ReadOnly = true` and emits clear guidance instead of failing with opaque permission errors.
4. **System Mode (`mode = "system"` / `--use-system-tex`):** Strictly uses `lualatex` found on `$PATH`; never downloads TinyTeX.

### 2.3 Streaming Download, Verification & Atomic Extraction
1. **Concurrency Lock:** Acquire exclusive OS file lock `<DataDir>/bootstrap.lock` before checking or mutating `<DataDir>/tinytex`. If another `recto` process holds the lock, display `Waiting for concurrent TinyTeX installation...` and poll with context cancellation until released.
2. **Release Resolution:** Default pinned monthly release version (e.g., `v2026.12`) embedded in `internal/bootstrap/manifest.go` with verified SHA-256 digests for every supported platform asset. Overridable via `--tinytex-version` or `RECTO_TINYTEX_MIRROR` (which fetches GitHub Releases API `https://api.github.com/repos/rstudio/tinytex-releases/releases/tags/<tag>` and reads asset `digest: "sha256:..."`).
3. **Resilient Streaming HTTP Download:**
   * Custom `http.Client` enforcing TLS 1.2+, connect timeout 15s, response header timeout 30s, idle timeout 60s, and no global timeout that would abort slow links (canceled exclusively via `ctx`).
   * Up to 4 retry attempts with exponential backoff + jitter (`1s, 2s, 4s, 8s`) on HTTP 429, 5xx, or transient stream EOF, using `Range` headers to resume partial downloads to `<DataDir>/downloads/<asset>.part`.
   * Computes streaming SHA-256 via `io.MultiWriter(outFile, sha256Hasher)` while reporting bytes read to `internal/ui/progress.go`.
   * Aborts immediately and deletes the `.part` file if computed SHA-256 differs from expected digest (Error `E0502`).
4. **Hardened Archive Extraction (`extract.go`):**
   * Supports `.tar.xz` (`github.com/ulikunitz/xz` + `archive/tar`), `.tar.gz`/`.tgz` (`compress/gzip` + `archive/tar`), and `.zip` (`archive/zip`).
   * **Zip-Slip & Tar-Slip Protection:** Every entry path is cleaned and verified via `filepath.Rel(stagingDir, targetPath)`; any relative path starting with `..` or absolute path causes immediate abort (`E0503`).
   * **Symlink Containment:** Every `tar.TypeSymlink` / `tar.TypeLink` target is resolved against its parent directory and verified to remain strictly inside `stagingDir`.
   * **Root Normalization:** Strips leading `.TinyTeX/` or `TinyTeX/` wrapper directory inside the archive so `<stagingDir>/bin/` and `<stagingDir>/texmf-dist/` land at predictable paths.
   * **Permissions:** Preserves executable bits (`0755` / `0644` masked safely, stripping setuid/setgid bits).
   * **Atomic Commit:** Extracts completely into `<DataDir>/tinytex.staging-<random>`, writes readiness marker `.recto-ready` (JSON recording version, timestamp, platform, `BinDir`), then atomically swaps via `os.Rename` into `<DataDir>/tinytex`. On any failure or `SIGINT`, cleans up `tinytex.staging-*`.

### 2.4 Initial `tlmgr` Pinning & LuaLaTeX Provisioning (`init_tlmgr.go`)
Immediately after extraction (before writing `.recto-ready`):
1. Run `tlmgr option docfiles 0`, `tlmgr option srcfiles 0`, `tlmgr option autobackup 0` to keep disk usage minimal and installs fast.
2. Probe configured CTAN repository reachability. If the upstream TeX Live release year has rolled past the pinned TinyTeX year (the annual TeX Live spring freeze mismatch), detect `tlmgr: Remote repository is newer than local` and automatically advise/switch to the matching `ftp.math.utah.edu/pub/tex/historic/systems/texlive/<year>/tlnet-final` archive URL or run `tlmgr update --self` when compatible.
3. Ensure core LuaLaTeX typesetting baseline is present via one batched call:
   `tlmgr install luatex lualatex-math luatexbase fontspec luaotfload microtype unicode-math amsmath graphics hyperref xcolor etoolbox`
4. Rebuild the isolated LuaTeX font database into `<DataDir>/texmf-var` via:
   `luaotfload-tool --update --quiet` (with `TEXMFVAR=<DataDir>/texmf-var`).

---

## 3. Smart Deterministic Multi-Pass Engine (`internal/engine`)

### 3.1 Clean Workspace & Isolation Guarantee (`workspace.go`)
Recto guarantees that the user's project directory stays completely free of TeX build detritus (`.aux`, `.log`, `.fls`, `.toc`, `.lof`, `.lot`, `.out`, `.bbl`, `.bcf`, `.blg`, `.run.xml`, `.idx`, `.ilg`, `.ind`, `.nav`, `.snm`, `.vrb`, `.xdv`).

* **Project Hash Derivation:**  
  `projectHash = hex(SHA256(filepath.Clean(absEntryTexPath)))[:16]`
* **Isolated Cache Directory:**  
  Default: `<project-root>/.recto/cache/<projectHash>/`  
  Override: `--cache-dir <dir>` or `RECTO_CACHE_DIR` (used automatically if `<project-root>` is read-only).
* **Subdirectory Skeleton Mirroring (Critical LuaLaTeX Fix):**  
  Before pass 1, walk `<project-root>` and create matching empty subdirectories inside `<cache-dir>` (skipping `.recto`, `.git`, `.hg`, `.svn`, `node_modules`, and any symlinks escaping `<project-root>`). This prevents TeX's notorious `I can't write on file 'chapters/intro.aux'` failure when `\include{subdir/file}` is used with `-output-directory`.
* **LuaLaTeX Invocation Contract (`runner.go`):**
  * **Working Directory (`cmd.Dir`):** `<project-root>` (ensures relative `\includegraphics`, `\input`, `\addbibresource`, and Lua `dofile` work identically to native invocation).
  * **Arguments:**
    ```text
    lualatex
      -interaction=nonstopmode
      -halt-on-error
      -file-line-error
      -recorder
      -output-directory=<abs-cache-dir>
      [-synctex=1 | -synctex=0]
      [-no-shell-escape | -shell-escape]
      -jobname=<jobname>
      <rel-or-abs-entry-tex>
    ```
  * **Environment Variables:**
    * `PATH`: `<BinDir><os.PathListSeparator><existing PATH>`
    * `max_print_line=10000`, `error_line=254`, `half_error_line=238`
    * `TEXMFOUTPUT=<abs-cache-dir>`
    * `TEXMFVAR=<DataDir>/texmf-var`
    * `TEXINPUTS=<project-root>//<sep><abs-cache-dir><sep>` (trailing separator preserves TeX Live defaults)
    * `BIBINPUTS=<project-root>//<sep><abs-cache-dir><sep>`
    * `BSTINPUTS=<project-root>//<sep><abs-cache-dir><sep>`
    * `LUAINPUTS=<project-root>//<sep><abs-cache-dir><sep>`
    * `OSFONTDIR`: appended with project-configured `[fonts].dirs` (e.g., `./fonts`) if specified in `recto.toml`.
* **Atomic Artifact Promotion:**
  * Only after full convergence succeeds:
    1. Copy `<cache-dir>/<jobname>.pdf` to `<target-dir>/.<jobname>.pdf.recto-tmp-<pid>`, `fsync`, close, and `os.Rename` to `<target-dir>/<jobname>.pdf`. (Prevents PDF previewers in VS Code/Skim/Zathura from reading truncated PDFs.)
    2. If `--synctex` is enabled (default `true` in `watch` and configurable in `build`), atomically promote `<jobname>.synctex.gz` alongside the PDF.
    3. If `--keep-logs` is enabled, atomically copy `<jobname>.log` to `<target-dir>/<jobname>.log`.
  * Extract final page count from the parsed `.log` (`Output written on ... (<N> pages, ... bytes)`).

### 3.2 SHA-256 Content-Addressable State Tracking (`state.go`)
After each `lualatex` pass `k`, Recto computes a deterministic **State Snapshot**:

1. **Tracked File Discovery:**
   * Inspect `<cache-dir>/<jobname>.fls` for all `OUTPUT <path>` entries matching auxiliary state extensions: `.aux`, `.toc`, `.lof`, `.lot`, `.out`, `.bbl`, `.bcf`, `.idx`, `.ind`, `.glo`, `.gls`, `.acn`, `.acr`, `.nav`, `.snm`, `.vrb`, `.lol`.
   * Also explicitly include `<jobname>.aux` and any `\include`-generated sub-`.aux` files in `<cache-dir>`.
   * Sort tracked paths lexicographically by normalized forward-slash relative path.
2. **State Digest Computation:**
   * For each tracked file, compute `SHA-256(fileBytes)` (filtering benign volatile comment lines starting with `%` in `.out`/`.bcf` only if proven timestamp-bearing; otherwise raw byte hash).
   * Compute composite pass digest `H_k = SHA-256(for each (path, sha256) in sortedTrackedFiles)`.
3. **Convergence Predicate:**
   Pass `k` has **converged** if and only if ALL four conditions hold:
   * `k >= 1` and (if `k == 1`, no tracked auxiliary file was newly created/non-empty that requires a second pass AND no rerun hints exist; if any `.aux`/`.toc`/`.out`/`.bcf` contains cross-reference/TOC/citation definitions, at least pass 2 runs to verify fixed-point stability).
   * Specifically: `H_k == H_{k-1}` (for `k >= 2`), OR (`k == 1` AND zero tracked state files have forward-reference markers AND zero auxiliary tools ran AND zero rerun warnings occurred).
   * No bibliography tool (`biber`/`bibtex`) or index tool (`makeindex`) ran after pass `k`.
   * The log parser reports zero rerun hints (`Label(s) may have changed`, `Rerun to get cross-references right`, `Rerun to get outlines right`, `Rerun to get citations correct`, `Table widths have changed`, `Please (re)run Biber`, `There were undefined references` when labels exist in `.aux`).

### 3.3 Automatic Bibliography & Index Orchestration (`bib.go`, `index.go`)

| Tool | Trigger Condition | Change Guard (Prevents Redundant Runs) | Execution Contract |
| :--- | :--- | :--- | :--- |
| **`biber`** | `<cache-dir>/<jobname>.bcf` exists AND contains `<bcf:citekey` or `<bcf:bibdata` | `SHA256(.bcf)` + `SHA256(referenced .bib inputs)` differs from last `biber` run | `biber --input-directory=<project-root> --output-directory=<cache-dir> <jobname>`. If `biber` binary missing and `!offline`, auto-install via `tlmgr install biber`. |
| **`bibtex`** | No active `.bcf` AND (`.aux` or sub-`.aux`) contains `\bibdata{` AND (`\citation{` or `\bibstyle{`) | Combined hash of extracted `\citation`, `\bibdata`, `\bibstyle` lines + `.bib` mtimes/hashes differs from last `bibtex` run | `bibtex <jobname>` with `cmd.Dir = <cache-dir>` and `BIBINPUTS`/`BSTINPUTS` set to `<project-root>`. |
| **`makeindex`** | `<cache-dir>/<jobname>.idx` exists AND size > 0 | `SHA256(.idx)` differs from last `makeindex` run | `makeindex <jobname>.idx` with `cmd.Dir = <cache-dir>`. |

If any auxiliary tool runs and succeeds, the engine marks `auxToolRan = true` (forcing a subsequent `lualatex` pass). If an auxiliary tool exits non-zero, its `.blg`/`.ilg` log is parsed into structured diagnostics (`E0410` Biber error, `E0411` BibTeX error, `E0412` MakeIndex error) and the build halts cleanly.

### 3.4 Infinite-Loop & Oscillation Protection
* **Hard Pass Ceiling:** Default `max_passes = 6` (configurable via `--max-passes`, range `1..15`). Package-resolution retries do **not** increment the convergence pass counter; they have an independent ceiling (`max_resolve_attempts = 20`).
* **Cycle Detection:** Store `seenDigests map[string]int` mapping `H_k -> passNumber`. If `H_k` matches `H_j` where `j < k - 1` (e.g., `H_3 == H_1` while `H_2 != H_1`), Recto immediately halts with exit code `4` and emits diagnostic **`E0402: Auxiliary state oscillation detected`**:
  * Diffs the per-file hash maps between pass `k-1` and pass `k` to name the exact oscillating file(s) (e.g., `main.aux`, `main.toc`).
  * Suggests common root causes (e.g., `varioref` page-boundary flip-flop, unstable `longtable` column widths, or Lua code emitting non-deterministic output).
* **Pass Cap Exceeded:** If pass `max_passes` completes without `H_k == H_{k-1}`, halts with exit code `4` and diagnostic **`E0401: Document did not converge after N passes`**, listing which tracked files changed on the final pass.

---

## 4. Tectonic-Style Auto-Package & Font Resolver (`internal/resolver`)

### 4.1 Missing Resource Detection Patterns
The resolver inspects both the real-time stdout stream (for early abort if needed) and the structured `pkg/texlog` output after a failed `lualatex` pass, classifying missing resources into three resource kinds:

| Kind | Trigger Log Signatures | Extracted Target |
| :--- | :--- | :--- |
| **TeX File** | `! LaTeX Error: File '<name>' not found.`, `! I can't find file '<name>'.`, `Cannot find '<name>'`, `kpathsea: Running mktextfm <name>` | Filename (`*.sty`, `*.cls`, `*.def`, `*.fd`, `*.clo`, `*.cfg`, `*.bbx`, `*.cbx`, `*.lbx`, `*.bst`, `*.lua`, `*.tex`, `<name>.tfm`) |
| **Font (`fontspec` / `luaotfload`)** | `Package fontspec Error: The font "<Name>" cannot be found.`, `luaotfload \| db : Font not found: <Name>`, `Font \...=<Name> not loadable: metric data not found` | Font family name or font filename (`*.otf`, `*.ttf`) |
| **Binary Tool** | Missing executable when invoking `biber` or `makeindex` | Tool name (`biber`, `makeindex`) |

### 4.2 Three-Tier Package Resolution Pipeline

1. **Tier 1 — Embedded Fast-Path Table (`builtin_map.json`):**
   * Compiled directly into the binary via `//go:embed`.
   * Maps the ~300 most common LaTeX files, non-obvious package renames, and OpenType font families to exact TeX Live package names (e.g., `tikz.sty -> pgf`, `beamer.cls -> beamer`, `t2aenc.def -> cyrillic`, `scrartcl.cls -> koma-script`, `luacode.sty -> luacode`, `unicode-math.sty -> unicode-math`, `Libertinus Serif -> libertinus-fonts`, `EB Garamond -> ebgaramond`, `Fira Sans -> fira`, `TeX Gyre Termes -> tex-gyre`, `Source Code Pro -> sourcecodepro`, `Inter -> inter`, `IBM Plex Sans -> plex`).
   * Zero subprocess overhead, works identically across platforms.
2. **Tier 2 — Persistent Local Cache (`<DataDir>/cache/pkg-index.json`):**
   * Stores resolved `target -> {package, resolved_at, is_font}` mappings with a 14-day TTL.
   * Avoids redundant `tlmgr search --global` network queries across projects.
3. **Tier 3 — `tlmgr search --global --file` with Disambiguation Heuristics (`search.go`):**
   * **TeX File Query:** Executes `tlmgr search --global --file "/<regex-escaped-filename>$"`.
   * **Font Name Query:** Normalizes `"Libertinus Serif"` -> lowercased token pattern (`libertinus` + `\.(otf|ttf)$`) and queries `tlmgr search --global --file`.
   * **Output Parsing:** Parses TeX Live's canonical indented search format:
     ```text
     tlmgr: package repository https://...
     pgf:
     	texmf-dist/tex/latex/pgf/frontendlayer/tikz.sty
     ```
   * **Deterministic Disambiguation Scoring** (when multiple packages match):
     1. Discard `collection-*`, `scheme-*`, platform suffix packages (`*.win32`, `*.x86_64-linux`, `*.universal-darwin`), and matches whose only hit is inside `texmf-dist/doc/` or `texmf-dist/source/`.
     2. **+100 pts:** Package name exactly equals base filename without extension (e.g., `siunitx.sty` -> `siunitx`).
     3. **+40 pts:** File path under `texmf-dist/tex/lualatex/` or `texmf-dist/tex/latex/`.
     4. **+35 pts:** For font queries, path under `texmf-dist/fonts/opentype/` or `texmf-dist/fonts/truetype/`.
     5. **+20 pts:** File path under `texmf-dist/tex/generic/` or `texmf-dist/bibtex/`.
     6. **-50 pts:** Package name contains `-obsolete`, `-old`, or path contains `/obsolete/`.
     7. **Tie-breaker:** Shortest package name, then lexicographically first (guarantees 100% deterministic selection across machines).

### 4.3 Installation, Font Cache Refresh & Retry Loop
* **Deduplication Guard:** Maintain `attemptedTargets map[string]bool` and `attemptedPkgs map[string]bool` within a build session. If a target was already resolved and installed—or already failed resolution—never retry it again (prevents infinite install loops on broken local paths or typos like `\usepackage{mytypo}`).
* **Batched Installation:** Executes `tlmgr install <pkg...>` with `ctx` cancellation.
* **Font Cache Trigger:** A package is flagged as font-bearing if either:
  * Triggered by a `Font` diagnostic, OR
  * `tlmgr info --list --only-installed <pkg>` (or the matched search path) contains `fonts/opentype/`, `fonts/truetype/`, or `fonts/type1/`.
  * When flagged, Recto immediately executes `luaotfload-tool --update --quiet` before retrying `lualatex`.
* **Offline & Frozen Guards:**
  * `--offline` or `RECTO_OFFLINE=1`: Never invokes `tlmgr search --global` or `tlmgr install`. Emits `E0301: Missing package in offline mode` with the exact package name (if known from Tier 1/2) and command to resolve later.
  * `--frozen`: Fails if a required package is absent from `recto.lock` (`E0303: Lockfile out of sync`).

### 4.4 Reproducible Manifest (`recto.toml`) & Lockfile (`recto.lock`)

#### `recto.toml` Schema (Human-Authored, Optional)
```toml
schema = 1

[project]
entry = "main.tex"                  # Default entry .tex file
output_dir = "."                    # Output directory for final PDF (relative to project root)
jobname = ""                        # Optional override for output PDF basename

[build]
synctex = true                      # Emit .synctex.gz alongside PDF
shell_escape = false                # Security default: disabled unless explicitly opted in
keep_logs = false                   # Copy raw .log next to PDF
strict = false                      # Surface box warnings and promote warnings to errors
max_passes = 6                      # Hard multi-pass convergence limit

[toolchain]
mode = "managed"                    # "managed" | "auto" | "system"
tinytex_version = "v2026.12"        # Pinned TinyTeX monthly release tag
repository = ""                     # Optional CTAN mirror URL override

[fonts]
dirs = ["./fonts"]                  # Extra project-local font directories added to OSFONTDIR

[packages]
extra = ["microtype", "booktabs"]   # Explicit packages pre-installed before build

[watch]
debounce_ms = 150                   # Trailing-edge filesystem debounce window
ignore = ["dist/**", "*.bak"]       # Additional glob ignore rules
```

#### `recto.lock` Schema (Machine-Generated, Commit to Git)
```toml
# Auto-generated by recto. Do not edit manually.
schema = 1
tinytex_version = "v2026.12"
texlive_year = 2026
repository = "https://mirror.ctan.org/systems/texlive/tlnet"

[[package]]
name = "biblatex"
revision = 74112
reason = "biblatex.sty"
font = false

[[package]]
name = "libertinus-fonts"
revision = 71804
reason = "font:Libertinus Serif"
font = true

[[package]]
name = "pgf"
revision = 73501
reason = "tikz.sty"
font = false
```

* **Cold CI Acceleration:** When `recto.lock` exists and local TinyTeX lacks some listed packages, Recto diffs `tlmgr list --only-installed` against `recto.lock` and performs **one single batched `tlmgr install <missing...>`** (plus one `luaotfload-tool --update` if any missing entry has `font = true`) BEFORE pass 1—eliminating N compile-fail-install cycles on CI runners.
* **Lockfile Ordering:** Entries are always sorted alphabetically by `name` to produce clean, minimal Git diffs.

---

## 5. Surgical Diagnostic & Log Parser (`pkg/texlog` & `internal/diagnostics`)

### 5.1 Three-Pass Finite-State Machine Parser (`pkg/texlog`)
Regex-only log scraping is strictly prohibited because TeX wraps arbitrary lines at column 79, splits file paths across lines, and nests parentheses ambiguously. `pkg/texlog` implements a deterministic three-pass pipeline:

#### Pass A: Line Unwrapper (`unwrap.go`)
* Even though Recto sets `max_print_line=10000`, external TeX configs, Lua callbacks, or `--keep-logs` fixtures may contain classic 79-byte hard-wrapped lines.
* **Reassembly Rules:**
  * Track raw line byte length `L`.
  * If `L == 79` (exact classic TeX wrap boundary) AND the line does not terminate a known self-contained record (e.g., blank line, `Transcript written on ...`, balanced `[1]` shipout), mark as continuation candidate.
  * Join continuation lines cleanly, preserving UTF-8 rune integrity when TeX splits a multi-byte sequence mid-character across the 79-byte boundary (buffer bytes before UTF-8 decoding!).
  * Never join across lines starting with `! `, `l.<digits> `, or a confirmed `file.tex:<line>: ` prefix unless the preceding line ended inside an open file path token.

#### Pass B: Paren-Balanced File-Stack Tracker (`filestack.go`)
* Maintains `fileStack []string` representing TeX's active `\input` / `\usepackage` hierarchy.
* Scans unwrapped lines character-by-character outside quoted strings:
  * On `(`: look ahead for a valid TeX path token (starts with `./`, `../`, `/`, `[A-Za-z]:\`, or ends with a known TeX extension `.tex`, `.sty`, `.cls`, `.aux`, `.def`, `.fd`, `.clo`, `.cfg`, `.bbl`, `.toc`, `.out`, `.lua`, or quote-wrapped `"path with spaces.tex"`).
    * If valid file opener: push normalized path onto `fileStack`.
    * Otherwise (e.g., `(see the transcript file...)`, `(Font) ...`, `(1)`): increment `nonFileParenDepth`.
  * On `)`: if `nonFileParenDepth > 0`, decrement it; else if `len(fileStack) > 1`, pop `fileStack`.
* Provides `CurrentFile()` as the authoritative fallback source file whenever a classic `! ` TeX error lacks a `-file-line-error` prefix.

#### Pass C: Diagnostic FSM (`parser.go`)
Explicit state transitions over unwrapped lines:

| Current State | Trigger | Next State / Action |
| :--- | :--- | :--- |
| `IDLE` | Matches `<path>:<line>: <msg>` (`-file-line-error`) | Emit/open `Error` diagnostic with exact `File` and `Line`; enter `ERROR_BODY`. |
| `IDLE` | Prefix `! Package <pkg> Error: <msg>` or `! Class <cls> Error: <msg>` | Open `Error` diagnostic tagged with `Package`/`Class`; enter `PACKAGE_ERROR_BODY` (captures indented `(<pkg>)   ...` continuation lines). |
| `IDLE` | Prefix `! LuaTeX error` or `[\directlua]:<line>:` | Open `LuaError` diagnostic; enter `LUA_TRACE_BODY` (captures Lua stack traceback lines). |
| `IDLE` | Prefix `! ` (classic TeX error) | Open `Error` diagnostic using `fileStack.CurrentFile()`; enter `ERROR_BODY`. |
| `IDLE` | Prefix `Overfull \hbox`, `Underfull \hbox`, `Overfull \vbox`, `Underfull \vbox` | Record `BoxWarning` with badness/pt-overflow & line range (`at lines 42--45`); remain `IDLE`. |
| `IDLE` | Prefix `LaTeX Warning:`, `Package <pkg> Warning:`, `LaTeX Font Warning:` | Open `Warning` diagnostic; enter `WARNING_BODY` (captures continuation lines indented with `(<pkg>)` or spaces until blank line), inspecting for rerun hints. |
| `ERROR_BODY` / `PACKAGE_ERROR_BODY` | Matches `l.<line> <beforeText>` | Set `Line = <line>`, capture `BeforeText`; enter `CONTEXT_AFTER` to read the next line's indented `<afterText>`. Exact column offset is derived from matching `<beforeText>` against source line `<line>`! |
| `CONTEXT_AFTER` | Next line | Capture `AfterText`, compute exact token span, return to `IDLE` (or `HELP_TEXT` if `Type H` / `See the ...` follows). |

### 5.2 Core Public Types (`pkg/texlog/types.go`)

| Type | Required Fields |
| :--- | :--- |
| `Severity` | Enum: `SeverityError`, `SeverityWarning`, `SeverityBoxWarning`, `SeverityInfo` |
| `Span` | `File string`, `Line int` (1-based), `Column int` (1-based, 0 if unknown), `Length int` (caret width) |
| `MissingResource` | `Kind` (`File` \| `Font` \| `Binary`), `Target string`, `RawMessage string` |
| `Diagnostic` | `Code string` (e.g. `E0101`), `Severity`, `Title string`, `Message string`, `Package string`, `Span`, `TeXBefore string`, `TeXAfter string`, `Note string`, `Help string` |
| `ParseResult` | `Diagnostics []Diagnostic`, `Missing []MissingResource`, `RerunHints []string`, `PageCount int`, `BoxWarningCount int`, `Fatal bool` |

### 5.3 Noise Filtering & `--strict` / `--verbose` Modes (`filter.go`)
* **Default Mode:**
  * Displays all `SeverityError` diagnostics as full Rust/Clang cards.
  * Displays actionable `SeverityWarning` diagnostics (undefined references/citations, missing glyphs, package warnings) as concise 1–2 line notices (capped at 10 with `... and N more warnings`).
  * **Suppresses** all `SeverityBoxWarning` (`Overfull/Underfull \hbox/\vbox`) and TeX startup/font-loading chatter completely.
* **`--verbose` Mode:** Prints suppressed box warnings, pass-by-pass timing, SHA-256 convergence transitions, and executed subprocess commands.
* **`--strict` Mode:** Surfaces all `SeverityBoxWarning` (exceeding 1.0pt overfull or badness >= 10000) and promotes unresolved warnings/citations/references to exit code `1`.
* **`--quiet` Mode:** Suppresses all non-error output (only prints fatal errors to `stderr`).
* **`--json` Mode:** Emits a single deterministic JSON object to `stdout` (`{success, pdf_path, pages, passes, duration_ms, installed_packages, diagnostics: [...]}`) for CI, editors, and AI coding agents.

### 5.4 Error Translation Catalog (`catalog.go`)
Minimum v1.0 catalog mappings (extensible table):

| Code | TeX Raw Signature | Human Translation & Actionable `help:` Hint |
| :--- | :--- | :--- |
| `E0101` | `Undefined control sequence` | Extracts the trailing `\macro` token from `TeXBefore`, computes Levenshtein distance (<=2) against common LaTeX macros (`\textbf`, `\textit`, `\section`, `\begin`, `\frac`, `\emph`, `\cite`, `\ref`, `\label`, `\usepackage`, `\includegraphics`), and suggests `did you mean '\textbf'?` or loading a package. |
| `E0102` | `Missing $ inserted` | Explains math-mode token (`_`, `^`, `\alpha`, `\sum`, etc.) used in text mode; suggests wrapping in `$ ... $` or escaping `\_`. |
| `E0103` | `Extra }, or forgotten $` / `Too many }'s` | Explains unbalanced braces or unclosed math delimiter; points caret at excess `}`. |
| `E0104` | `File ended while scanning use of` | Explains unclosed `{` or `\begin{...}` argument reaching EOF; identifies the macro name from the log. |
| `E0105` | `LaTeX Error: \begin{X} on input line N ended by \end{Y}` | Highlights mismatched environment tags with both opening line `N` and closing line. |
| `E0106` | `Misplaced alignment tab character &` | Explains unescaped `&` outside `tabular`/`align`; suggests `\&`. |
| `E0107` | `LaTeX Error: Environment X undefined` | Suggests the package commonly providing environment `X` (e.g., `align` -> `amsmath`, `tikzpicture` -> `tikz`, `lstlisting` -> `listings`). |
| `E0201` | `Package fontspec Error: The font "X" cannot be found` | Explains OpenType/TrueType font not found in TeX tree or system fonts; suggests checking spelling, placing `.ttf`/`.otf` in `[fonts].dirs`, or installing a CTAN font package. |
| `E0202` | `LuaTeX error` / `[\directlua]:` | Formats the embedded Lua line number and runtime error cleanly without raw TeX token dump. |
| `E0301` | Missing package/font in `--offline` mode | Names the missing file/font and the exact `recto pkg install <pkg>` command to run when online. |
| `E0302` | Unresolvable package after CTAN search | Names the file not found in TeX Live; suggests checking `\usepackage` spelling or local relative path. |
| `E0303` | Lockfile mismatch in `--frozen` mode | Lists packages needed by document but absent from `recto.lock`. |
| `E0401` | Non-convergence after `max_passes` | Lists exact auxiliary files whose hashes kept mutating. |
| `E0402` | Auxiliary state oscillation cycle | Names the oscillating files and cycle period (`pass 1 == pass 3`). |
| `E0410` | Biber failure | Renders `.blg` error lines (`Found BibTeX data source...`, syntax errors in `.bib` with exact `.bib` line snippet!). |
| `E0411` | BibTeX failure | Renders `.blg` error lines (duplicate keys, missing fields, broken `.bst`). |
| `E0501`–`E0505` | Bootstrap / Checksum / Zip-Slip / Permissions | Clear remediation steps (`recto doctor --fix`, proxy env vars, disk space). |

### 5.5 Source Context & Caret Alignment (`context.go`, `renderer.go`)
1. Reads lines `[max(1, L-2) .. min(EOF, L+2)]` from `Span.File` (resolving relative paths against `<project-root>`).
2. Expands tabs (`\t`) to 4 spaces consistently for both display text and column calculation.
3. **Caret Positioning Algorithm:**
   * If `TeXBefore` is present (from `l.<L> <TeXBefore>`), locate `strings.TrimLeft(TeXBefore, ".")` inside source line `L`.
   * Place the caret at the end of the matched prefix—or if the error is `Undefined control sequence`, underline the exact trailing `\command` token in `TeXBefore` (`Length = utf8.RuneCountInString(token)`).
   * If source file is unreadable or line `L` is out of bounds (e.g., macro expanded from `.sty` or `.aux`), fall back gracefully to displaying the sanitized TeX `TeXBefore + TeXAfter` snippet labeled `[expanded macro context]`.

---

## 6. CLI Commands & Developer Ergonomics

### 6.1 Global Flags & Exit Codes

**Global Flags (inherited by all subcommands):**
* `--verbose`, `-v`: Detailed pass timings, subprocess logs, suppressed warnings.
* `--quiet`, `-q`: Suppress progress and warnings; emit only errors.
* `--no-color`: Disable ANSI colors (also respects `NO_COLOR` and `RECTO_NO_COLOR`).
* `--tex-root <path>`: Override TeX Live / TinyTeX root directory.
* `--use-system-tex`: Force system `$PATH` TeX Live instead of managed TinyTeX.
* `--config <path>`: Explicit path to `recto.toml`.
* `--version`: Print semantic version, commit SHA, build date, Go version, and managed TinyTeX version.

**Deterministic Exit Codes:**
| Code | Meaning |
| :--- | :--- |
| `0` | Success |
| `1` | LaTeX / Lua / Bibliography compilation error (or `--strict` warning promotion) |
| `2` | CLI argument error, invalid `recto.toml`/`recto.lock`, or entry file not found |
| `3` | Bootstrapper, network, checksum, or package resolution error |
| `4` | Multi-pass non-convergence or auxiliary state oscillation |
| `130` | Terminated by `SIGINT` / `SIGTERM` |

### 6.2 Subcommand Reference

#### `recto build [file.tex]`
Compiles a LuaLaTeX document to PDF cleanly.
* **Entry Resolution Order:** (1) explicit positional `[file.tex]`, (2) `[project].entry` in `recto.toml`, (3) if exactly one `.tex` file in cwd contains `\documentclass`, select it automatically (otherwise fail with `exit 2` listing candidates).
* **Flags:**
  * `-o, --output <dir-or-pdf>`: Output directory or explicit `.pdf` filename.
  * `--synctex` (default `true`): Emit `<jobname>.synctex.gz` beside PDF (`--synctex=false` to disable).
  * `--keep-logs` (default `false`): Copy raw `<jobname>.log` beside PDF.
  * `--shell-escape` (default `false`): Enable `\write18` (required for `minted` / `svg`); prints a subtle amber security badge in verbose mode.
  * `--offline` (default `false`): Disable all network calls (bootstrap, `tlmgr search/install`).
  * `--frozen` (default `false`): Require `recto.lock` and prohibit resolving/installing undeclared packages.
  * `--strict` (default `false`): Surface overfull/underfull box warnings and fail on unresolved warnings.
  * `--max-passes <int>` (default `6`): Override hard pass cap.
  * `--json` (default `false`): Emit structured JSON build report to stdout.
  * `--no-lock` (default `false`): Do not create or update `recto.lock`.

#### `recto watch [file.tex]`
Continuous incremental build loop for sub-second edit-save-preview workflows.
* **Flags:** Inherits all `build` flags (defaulting `--synctex=true`) plus `--debounce <duration>` (default `150ms`) and `--clear` (clear screen before each rebuild).
* **Watcher Architecture (`internal/watcher`):**
  * Recursively registers directories under `<project-root>` via `fsnotify`, automatically adding newly created subdirectories on `fsnotify.Create`.
  * Dynamically adds external input files recorded in `<cache-dir>/<jobname>.fls` (`INPUT` lines outside `texmf-dist`) so edits to shared parent `.bib` or `.cls` files trigger rebuilds!
  * **Default Ignore Filter:** `.recto/**`, `.git/**`, output `.pdf`, `.synctex.gz`, `.log`, editor temp/swap files (`*~`, `*.swp`, `*.swo`, `.#*`, `4913`, `*.tmp`), plus patterns from `.gitignore` and `[watch].ignore`.
  * **Smart Cancellation:** On file modification, starts/resets the trailing-edge debounce timer (`150ms`). If a build is currently running when a new debounced save fires, immediately cancels the in-flight build's `context.Context` (killing `lualatex` cleanly via `internal/proc`), waits for process reap, and starts the fresh build with warm cache state intact.
  * **Incremental Speed:** Reuses `.aux`/`.bbl`/`.toc` inside `.recto/cache/<hash>/` across saves; if references/toc did not change, compilation converges in **1 single pass**!

#### `recto init [dir]`
Scaffolds a clean, idiomatic modern LuaLaTeX workspace.
* **Flags:** `--template <article|report|thesis|beamer>` (default `article`), `--force` (overwrite existing files), `--no-vscode` (skip `.vscode/settings.json`).
* **Generated Files:**
  * `main.tex`: Clean UTF-8 LuaLaTeX document using `fontspec`, `microtype`, `hyperref`, and `biblatex` (with `backend=biber`).
  * `references.bib`: Sample bibliography entry.
  * `recto.toml`: Pre-populated project manifest.
  * `.gitignore`: Ignores `.recto/`, `*.pdf` (commented option), `*.synctex.gz`, OS clutter.
  * `.vscode/settings.json`: Ready-to-use LaTeX Workshop recipe invoking `recto build --synctex %DOC%` with PDF tab preview and SyncTeX enabled.

#### `recto doctor`
Runs non-destructive environment & toolchain health diagnostics.
* **Flags:** `--fix` (auto-rebuilds stale `luaotfload` DB, prunes orphaned `.staging-*` dirs, repairs `tlmgr` options), `--json`.
* **Checks Performed:**
  1. Host OS, architecture, Linux libc (`glibc`/`musl`), terminal capabilities.
  2. Active TeX distribution (managed TinyTeX vs system TeX Live), root path, write permissions.
  3. Binary availability & versions: `lualatex`, `tlmgr`, `luaotfload-tool`, `biber`, `bibtex`, `makeindex`.
  4. LuaTeX font database (`luaotfload-names.lua.gz` / `.luc`) presence, readability, and age.
  5. Network reachability to GitHub (`tinytex-releases`) and active `tlmgr` CTAN mirror (skipped gracefully if `--offline`).
  6. Disk usage summary of managed TinyTeX and local/project caches.

#### `recto clean`
Removes build artifacts cleanly.
* **Default:** Removes `<project-root>/.recto/cache/` for the current project.
* **Flags:** `--all` (also removes `<DataDir>/cache/pkg-index.json` and orphaned downloads; never deletes TinyTeX itself unless `--purge-toolchain` is explicitly passed with confirmation), `--dry-run`.

#### `recto pkg <subcommand>`
First-class TeX Live package & lockfile manager.
* `recto pkg install <pkg...>`: Installs via managed `tlmgr`, refreshes `luaotfload-tool --update` if font-bearing, and updates `recto.lock` if inside a project.
* `recto pkg remove <pkg...>`: Removes package via `tlmgr remove` and prunes from `recto.lock`.
* `recto pkg list [--lock]`: Lists installed TinyTeX packages (or packages pinned in `recto.lock`) with revisions.
* `recto pkg search <query>`: Searches CTAN packages/files via `tlmgr search --global`.
* `recto pkg sync`: Installs every package declared in `recto.lock` and `[packages].extra` (ideal for Dockerfiles & CI caching).
* `recto pkg update`: Runs `tlmgr update --self --all` and refreshes font database.

---

## 7. Release, Cross-Compilation & CI Readiness

### 7.1 GoReleaser v2 Specification (`.goreleaser.yaml`)

```yaml
# yaml-language-server: $schema=https://goreleaser.com/static/schema.json
version: 2
project_name: recto

before:
  hooks:
    - go mod tidy
    - go vet ./...

builds:
  - id: recto
    main: ./cmd/recto
    binary: recto
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -s -w
      - -X github.com/Rhythm2310/recto-tex/cmd/recto.version={{.Version}}
      - -X github.com/Rhythm2310/recto-tex/cmd/recto.commit={{.ShortCommit}}
      - -X github.com/Rhythm2310/recto-tex/cmd/recto.date={{.Date}}
    goos:
      - linux
      - darwin
      - windows
    goarch:
      - amd64
      - arm64

archives:
  - id: default
    formats:
      - tar.gz
    format_overrides:
      - goos: windows
        formats:
          - zip
    name_template: >-
      {{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}
    files:
      - LICENSE
      - README.md

checksum:
  name_template: "checksums.txt"
  algorithm: sha256

sboms:
  - artifacts: archive

changelog:
  sort: asc
  use: github
  filters:
    exclude:
      - "^docs:"
      - "^test:"
      - "^chore:"

brews:
  - name: recto
    repository:
      owner: Rhythm2310
      name: homebrew-tap
      token: "{{ .Env.HOMEBREW_TAP_GITHUB_TOKEN }}"
    homepage: "https://github.com/Rhythm2310/recto-tex"
    description: "LuaLaTeX power. Tectonic simplicity."
    license: "MIT"
    test: |
      system "#{bin}/recto", "--version"

scoops:
  - name: recto
    repository:
      owner: Rhythm2310
      name: scoop-bucket
      token: "{{ .Env.SCOOP_BUCKET_GITHUB_TOKEN }}"
    homepage: "https://github.com/Rhythm2310/recto-tex"
    description: "LuaLaTeX power. Tectonic simplicity."
    license: "MIT"
```

### 7.2 GitHub Actions CI Matrix (`.github/workflows/ci.yml`)

```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
      - uses: golangci/golangci-lint-action@v6
        with:
          version: latest

  test:
    strategy:
      fail-fast: false
      matrix:
        os: [ubuntu-latest, macos-latest, windows-latest]
        go: ["1.24", "1.26"]
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: ${{ matrix.go }}
      - name: Run unit and mock integration tests
        run: go test -race -count=1 ./...
      - name: Verify CGO-free build
        env:
          CGO_ENABLED: "0"
        run: go build -trimpath ./cmd/recto

  e2e-real-tinytex:
    if: github.event_name == 'push' && github.ref == 'refs/heads/main'
    strategy:
      fail-fast: false
      matrix:
        os: [ubuntu-latest, macos-latest, windows-latest]
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
      - name: Cache managed TinyTeX
        uses: actions/cache@v4
        with:
          path: ${{ runner.temp }}/recto-e2e-home
          key: tinytex-${{ runner.os }}-v2026.12
      - name: Run real TinyTeX end-to-end suite
        env:
          RECTO_HOME: ${{ runner.temp }}/recto-e2e-home
          RECTO_E2E: "1"
        run: go test -v -tags=e2e -timeout=10m ./internal/engine/... ./cmd/recto/...
```

### 7.3 Testing Strategy & Mock TeX Fixtures
1. **Tier 1 — Pure Unit Tests (Zero Subprocesses, <1s):**
   * Table-driven FSM tests for `pkg/texlog` using >=15 real-world captured `.log` fixtures under `testdata/logs/` (79-col wrapped paths, split UTF-8 characters, unmatched parens in prose, nested `\input`, `fontspec` missing fonts, `\directlua` stack traces, `biblatex` rerun warnings, `Overfull \hbox` floods, `Undefined control sequence` caret accuracy).
   * Table-driven tests for `internal/resolver` disambiguation scoring against captured `tlmgr search` fixtures under `testdata/tlmgr/`.
   * Archive extractor tests constructing adversarial in-memory `.tar.gz`, `.tar.xz`, and `.zip` payloads (path traversal `../../etc/passwd`, absolute paths, escaping symlinks) asserting `E0503` rejection.
   * SHA-256 state snapshot & oscillation cycle detector tests (1-pass convergence, 3-pass TOC convergence, period-2 ping-pong cycle, `max_passes` exhaustion).
2. **Tier 2 — Deterministic Mock-TeX Integration Tests (Every PR, All 3 OSes, <5s):**
   * Uses the idiomatic Go `TestHelperProcess` / compiled shim binary pattern (`lualatex`, `tlmgr`, `biber`, `bibtex`, `makeindex`, `luaotfload-tool` shims written into `t.TempDir()` and injected via `--tex-root`).
   * Shims read scenario directives from environment variables to simulate:
     * Multi-pass `.aux`/`.toc`/`.bcf` mutations + `biber` invocation.
     * Pass-1 missing `tikz.sty` -> `tlmgr search` -> `tlmgr install pgf` -> Pass-1 retry -> success + `recto.lock` emission.
     * Pass-1 missing `"Libertinus Serif"` font -> `tlmgr install libertinus-fonts` -> `luaotfload-tool --update` -> retry -> success.
     * Hung `lualatex` sleeping 60s -> `context.Cancel()` -> verifies process & child process terminate within `<500ms` with zero zombie processes on Unix and Windows.
     * `httptest.NewServer` serving mock TinyTeX `.tar.xz` / `.zip` archives with valid & corrupted SHA-256 checksums + simulated mid-stream 503 retry recovery.
3. **Tier 3 — Real TinyTeX E2E Suite (`-tags=e2e`, Main Branch & Pre-Release):**
   * Compiles genuine LuaLaTeX projects (multi-file `\include{chapters/...}`, `fontspec`, `microtype`, `biblatex`+`biber`, missing CTAN package auto-install, SyncTeX verification) against live TinyTeX on Linux, macOS, and Windows.
