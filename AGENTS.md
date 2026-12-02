# Recto — Autonomous Coding Agent Playbook (`AGENTS.md`)

This document is the binding engineering contract for autonomous coding agents implementing **Recto** (`github.com/Rhythm2310/recto-tex`). Read `SPEC.md` completely before modifying code. Every architectural decision in `SPEC.md` is authoritative; do not invent alternative layouts, flags, schemas, or dependencies without explicit human approval.

---

## 1. Quick Orientation & Invariants

* **Module:** `github.com/Rhythm2310/recto-tex` (`go 1.24`, `CGO_ENABLED=0`).
* **Strict Dependency Allowlist:** `spf13/cobra`, `charmbracelet/lipgloss`, `fsnotify/fsnotify`, `BurntSushi/toml`, `ulikunitz/xz`, `golang.org/x/sys`, `golang.org/x/term`. Do **not** add any other third-party packages.
* **Clean Workspace Rule:** `recto build` must NEVER leave `.aux`, `.log`, `.fls`, `.toc`, `.out`, `.bbl`, `.bcf`, `.idx`, or `.blg` files in the user's source directory (except `.log` when `--keep-logs` is explicitly passed).
* **No Global Pollution Rule:** Managed TinyTeX lives strictly inside `DataDir/tinytex`. Never invoke `tlmgr path add` or alter user shell profiles.
* **Always Compilable Mainline:** Every milestone ends with `go build ./cmd/recto` succeeding and `go test -race ./...` passing cleanly.

---

## 2. Ordered Implementation Milestones (Epics 1 to 7)

Execute epics strictly in numerical order. Do **not** begin Epic `N+1` until Epic `N` satisfies every item in its Verification Criteria and the Definition of Done (Section 4).

### Epic 1: Core Foundation, CLI Skeleton, Config & Process Control
**Objective:** Establish the Go module, Cobra CLI skeleton, cross-platform path resolution, `recto.toml`/`recto.lock` schemas, adaptive UI theme, and rock-solid process-group runner.

* **Packages to Implement:**
  * `pkg/manifest/types.go` (`ProjectConfig`, `Lockfile`, validation methods)
  * `internal/config/` (`paths.go`, `project.go`, `lockfile.go`)
  * `internal/proc/` (`proc.go`, `proc_unix.go`, `proc_windows.go`)
  * `internal/ui/` (`theme.go`, `spinner.go`, `progress.go`)
  * `cmd/recto/` (`main.go`, `root.go`, stub subcommands returning clean unimplemented notices where needed)
* **Key Requirements:**
  * `cmd/recto/main.go` binds `signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)` and translates typed errors into exact exit codes (`0, 1, 2, 3, 4, 130`).
  * `internal/proc` kills entire process trees (parent + grandchildren) on `ctx.Done()` using `Setpgid` + `-pid` signals on Unix and Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) on Windows.
  * `internal/ui` honors `NO_COLOR`, `RECTO_NO_COLOR`, `TERM=dumb`, and non-TTY detection automatically.
* **Verification Gate:**
  * Unit tests for XDG/macOS/Windows path resolution, `recto.toml`/`recto.lock` round-trip parsing, and `internal/proc` child-tree termination under context cancellation (must terminate sleeping child+grandchild in `<1s` with zero orphan processes).
  * `go build ./cmd/recto && ./recto --version && go test -race ./...` passes.

---

### Epic 2: Zero-Config TinyTeX Bootstrapper
**Objective:** Implement cross-platform TinyTeX discovery, streaming download with retry + SHA-256 verification, Zip-Slip-hardened extraction, atomic swap, and initial `tlmgr` + `luaotfload` provisioning.

* **Packages to Implement:**
  * `internal/bootstrap/` (`platform.go`, `manifest.go`, `download.go`, `extract.go`, `flock_unix.go`, `flock_windows.go`, `init_tlmgr.go`, `bootstrap.go`)
* **Key Requirements:**
  * OS/Arch/libc detection covering `darwin/{amd64,arm64}`, `linux/{amd64,arm64}` (`glibc` + `musl`), `windows/{amd64,arm64}`.
  * Pure-Go extraction for `.tar.xz` (`ulikunitz/xz`), `.tar.gz`/`.tgz`, and `.zip` with path-traversal and symlink-escape rejection (`E0503`).
  * Staging directory extraction + `.recto-ready` sentinel + atomic `os.Rename`, protected by OS file lock (`bootstrap.lock`).
  * Existing TeX detection (`mode = managed | auto | system`, `RECTO_TEX_ROOT`, `--use-system-tex`), accurately flagging read-only system installations.
* **Verification Gate:**
  * `httptest.NewServer` tests covering: happy-path `.tar.gz`, `.tar.xz`, and `.zip` bootstrap; SHA-256 mismatch rejection (`E0502`); transient HTTP 503 retry recovery; context cancellation cleanup (no leftover `.staging-*`); adversarial Zip-Slip/Tar-Slip/symlink-escape archive rejection (`E0503`); concurrent file-lock serialization test.
  * `go test -race ./...` passes.

---

### Epic 3: Surgical Log Parser & Diagnostic Renderer
**Objective:** Build the zero-regex-hack, three-pass FSM TeX log parser and Rust/Clang-inspired terminal & JSON diagnostic renderer.

* **Packages to Implement:**
  * `pkg/texlog/` (`types.go`, `unwrap.go`, `filestack.go`, `parser.go`)
  * `internal/diagnostics/` (`catalog.go`, `context.go`, `filter.go`, `renderer.go`)
  * `testdata/logs/` (minimum 15 realistic broken `.log` fixtures)
* **Key Requirements:**
  * Pass A unwrapper handles 79-byte hard wraps including split multi-byte UTF-8 sequences.
  * Pass B file-stack tracks nested `(.tex/.sty/.cls)` openers while ignoring non-file parentheses like `(see the transcript file...)` and `(Font)`.
  * Pass C FSM handles `-file-line-error`, classic `! `, `! Package X Error:`, `! LuaTeX error`, `[\directlua]:`, `Overfull/Underfull` box warnings, rerun hints, and missing file/font extraction.
  * Renderer extracts `+/- 2` lines from actual `.tex` source files, expands tabs, computes accurate caret positions from `l.<N>` split prefixes, translates all cataloged errors (`E0101`–`E0505`), and supports `--strict`, `--verbose`, `--quiet`, `--no-color`, and `--json`.
* **Verification Gate:**
  * Comprehensive table-driven tests across all 15+ `testdata/logs/` fixtures asserting exact file, line, column, code, severity, missing resource targets, rerun hints, and golden rendered output snapshots (plain & ANSI).
  * Fuzz test (`FuzzParseLog`) in `pkg/texlog` ensuring zero panics or infinite loops on arbitrary malformed byte slices.
  * `go test -race ./...` passes.

---

### Epic 4: Smart Deterministic Multi-Pass Engine
**Objective:** Implement isolated workspace management, SHA-256 convergence tracking, cycle detection, `biber`/`bibtex`/`makeindex` orchestration, and wire up `recto build`.

* **Packages to Implement:**
  * `internal/engine/` (`workspace.go`, `state.go`, `runner.go`, `bib.go`, `index.go`, `engine.go`)
  * `cmd/recto/build.go` (full flag set wired to engine & renderer)
* **Key Requirements:**
  * Deterministic `.recto/cache/<projectHash>/` isolation + pre-pass relative subdirectory skeleton mirroring (so `\include{chapters/ch1}` works cleanly).
  * Exact `lualatex` environment (`max_print_line=10000`, `TEXMFOUTPUT`, `TEXINPUTS`, `BIBINPUTS`, `BSTINPUTS`, `LUAINPUTS`, `TEXMFVAR`, `OSFONTDIR`) with `-no-shell-escape` by default.
  * SHA-256 content-addressable tracking of `.fls`-recorded auxiliary outputs + oscillation cycle detection (`E0402`) + hard pass ceiling (`E0401`).
  * Automatic `biber` (`.bcf`), `bibtex` (`.aux` `\bibdata`+`\citation`), and `makeindex` (`.idx`) orchestration with change guards so auxiliary tools never re-run needlessly.
  * Atomic temp-file + `os.Rename` promotion of final `.pdf` (and optional `.synctex.gz`, `.log`).
* **Verification Gate:**
  * Mock-TeX shim integration tests covering: 1-pass simple build; 3-pass TOC convergence; `biblatex`+`biber` cycle; classic `bibtex` cycle; `makeindex` cycle; `\include{subdir/a}` skeleton mirroring; period-2 oscillation detection (`E0402`); `max_passes` cap (`E0401`); clean workspace assertion (zero stray aux files in source dir); `Ctrl+C` cancellation test.
  * `go build ./cmd/recto && go test -race ./...` passes.

---

### Epic 5: Tectonic-Style Auto-Package, Font Resolver & Lockfile
**Objective:** Implement 3-tier missing package/font resolution, automatic `tlmgr install` + `luaotfload-tool --update`, seamless pass retry, cold-CI lockfile sync, and `recto pkg`.

* **Packages to Implement:**
  * `internal/resolver/` (`builtin_map.json`, `cache.go`, `search.go`, `installer.go`, `resolver.go`)
  * Wire resolver into `internal/engine/engine.go`
  * `cmd/recto/pkg.go` (`install`, `remove`, `list`, `search`, `sync`, `update`)
* **Key Requirements:**
  * `builtin_map.json` includes >=250 curated common LaTeX `.sty`/`.cls`/`.def` files and OpenType font families.
  * `search.go` parses `tlmgr search --global --file` output using the exact scoring/disambiguation rules in `SPEC.md` §4.2 (excluding `doc/`, `collection-*`, `scheme-*`, platform-specific binaries).
  * Per-build deduplication map guarantees zero infinite install retries on non-existent packages.
  * Automatic `luaotfload-tool --update` triggered whenever a font package installs.
  * Full `--offline` (`E0301`) and `--frozen` (`E0303`) enforcement, deterministic sorted `recto.lock` updates, and single-batch pre-pass lockfile hydration.
* **Verification Gate:**
  * Table-driven disambiguation tests using `testdata/tlmgr/` fixtures.
  * Mock-TeX integration tests: missing `.sty` auto-install + retry + lockfile write; missing `fontspec` font -> `tlmgr install` + `luaotfload-tool --update` + retry; unresolvable typo terminates after 1 attempt (`E0302`); `--offline` and `--frozen` fail fast with exact exit code `3`; cold CI `recto pkg sync` single-batch install verification.
  * `go test -race ./...` passes.

---

### Epic 6: Sub-Second Debounced Watcher, Scaffolding, Doctor & Clean
**Objective:** Complete all remaining developer ergonomics commands so the CLI is feature-complete for daily writing and IDE workflows.

* **Packages to Implement:**
  * `internal/watcher/` (`debounce.go`, `watcher.go`, `session.go`)
  * `internal/scaffold/` (`scaffold.go`, `templates/*`)
  * `cmd/recto/watch.go`, `cmd/recto/init.go`, `cmd/recto/doctor.go`, `cmd/recto/clean.go`
* **Key Requirements:**
  * Watcher ignores `.recto/`, `.git/`, output `.pdf`, `.synctex.gz`, editor swap files, and `.gitignore` patterns; dynamically registers `.fls` external dependencies; debounces bursts (`150ms`); cancels in-flight compilation immediately upon fresh save.
  * `recto init` scaffolds `main.tex`, `references.bib`, `recto.toml`, `.gitignore`, and `.vscode/settings.json` across `article`, `report`, `thesis`, and `beamer` templates.
  * `recto doctor` runs all 6 health checks cleanly, outputs readable status table or `--json`, and supports `--fix`.
  * `recto clean` removes project cache safely with `--dry-run` and `--all`.
* **Verification Gate:**
  * Debouncer burst-coalescing & cancel-on-new-save tests (deterministic virtual clock or tight race-safe synchronization—no flaky sleeps!).
  * `init` scaffold tests verifying all 4 templates generate valid `recto.toml` and valid JSON `.vscode/settings.json`.
  * `doctor` & `clean` tests against temporary workspaces and mock toolchains.
  * `go test -race ./...` passes.

---

### Epic 7: End-to-End Hardening, Cross-Compilation & Release Readiness
**Objective:** Add CI/GoReleaser pipelines, live TinyTeX E2E tests (`-tags=e2e`), cross-platform build checks, and performance/polish verification for v1.0.

* **Files to Deliver:**
  * `.goreleaser.yaml` (exact v2 spec from `SPEC.md` §7.1)
  * `.github/workflows/ci.yml` and `.github/workflows/release.yml`
  * `.golangci.yml` (enforcing `errcheck`, `govet`, `staticcheck`, `errorlint`, `gosec`, `nilerr`, `bodyclose`, `contextcheck`)
  * `testdata/projects/` real LuaLaTeX integration suites + `*_e2e_test.go` (`//go:build e2e`)
* **Verification Gate:**
  * Cross-compile verification succeeds with `CGO_ENABLED=0` for all 6 release targets (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`).
  * `go vet ./...`, `golangci-lint run`, and `go test -race -count=1 ./...` report zero issues.
  * `goreleaser check` validates `.goreleaser.yaml` with zero warnings (if `goreleaser` is available in environment).

---

## 3. Coding Standards & Mandatory Guardrails

### 3.1 Idiomatic Go & Error Handling
* **Always wrap errors with context:** Use `fmt.Errorf("<pkg>: <operation> %s: %w", subject, err)` so root causes stay inspectable via `errors.Is` and `errors.As`.
* **Typed Domain Errors:** Define exported sentinel/typed errors (`ErrCompilationFailed`, `ErrOffline`, `ErrFrozenLockfile`, `ErrOscillation`, `ErrChecksumMismatch`, `ErrPathTraversal`) so `cmd/recto/main.go` maps exit codes deterministically—never match error strings with `strings.Contains` in production control flow.
* **No Silent Swallowing:** Every `Close()` on writable files MUST check its error (especially atomic PDF promotion and archive extraction). Never ignore `err` with `_` unless explicitly documented why it is harmless (e.g., best-effort `os.Remove` during error cleanup).
* **No Panics:** Application code must never call `panic` on user input, corrupted TeX logs, or network failures.

### 3.2 Context Cancellation & Zero-Zombie Subprocesses
* Every function performing I/O, subprocess execution, archive extraction, or network calls MUST accept `ctx context.Context` as its first parameter.
* **Never call `exec.Command` directly outside `internal/proc`.** All TeX/tlmgr/biber invocations MUST flow through `internal/proc.Runner`.
* **Unix Termination (`proc_unix.go`):**
  * Set `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}`.
  * Configure `cmd.Cancel` to send `syscall.SIGTERM` to `-cmd.Process.Pid` (the entire process group) and set `cmd.WaitDelay = 2 * time.Second` (Go's `os/exec` escalates to killing the process after `WaitDelay`, and `internal/proc` sends `SIGKILL` to `-cmd.Process.Pid` if still alive).
* **Windows Termination (`proc_windows.go`):**
  * Create a Windows Job Object (`windows.CreateJobObject`) configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.
  * Start the child process with `CREATE_NEW_PROCESS_GROUP` (or suspended -> `AssignProcessToJobObject` -> resume thread) so all spawned `luahbtex.exe` / `perl.exe` (`tlmgr`) descendants inherit job membership.
  * On `ctx.Done()`, terminate the Job Object (`windows.TerminateJobObject`) and close the handle; fall back to `taskkill /T /F /PID <pid>` only if Job Object attachment fails (e.g., nested restricted environment).

### 3.3 Cross-Platform Path & Filesystem Hygiene
* **OS Paths vs Logical Paths:**
  * Use `path/filepath` strictly for local OS filesystem operations.
  * Use `path` (always forward slashes) for URLs, `.tar`/`.zip` internal entry names, `.fls` normalized keys, and `recto.lock` portable keys.
* **Spaces & Unicode in Paths:** Never concatenate shell command strings or invoke `/bin/sh -c` / `cmd /C`. Always pass argument slices directly to `exec.CommandContext`. Ensure Windows paths containing spaces (e.g., `C:\Users\Jane Doe\AppData\Local\recto`) work end-to-end without quoting bugs.
* **Environment Path Lists:** Always join `TEXINPUTS`, `BIBINPUTS`, `BSTINPUTS`, `LUAINPUTS`, and `PATH` using `string(os.PathListSeparator)` (`:` on Unix, `;` on Windows) and preserve the trailing separator required by Kpathsea.
* **Atomic Writes:** Every persistent file write (`.pdf`, `.synctex.gz`, `recto.lock`, `pkg-index.json`, `.recto-ready`) MUST write to a sibling temp file in the same directory and atomically `os.Rename` (handling Windows target-exists semantics cleanly).

### 3.4 Parser & Resolver Discipline
* **Ban on Brittle Regex-Only Hacks:** Do NOT implement log parsing or file-stack extraction with single multiline regular expressions. You MUST implement the three-pass FSM (`unwrap.go` -> `filestack.go` -> `parser.go`) specified in `SPEC.md` §5.1.
* **Real-World Fixtures Mandatory:** Every bug fix or new diagnostic rule added to `pkg/texlog` or `internal/resolver` MUST include a corresponding table-driven regression fixture in `testdata/logs/` or `testdata/tlmgr/`.
* **Bounded Memory:** Stream HTTP downloads and archive extractions; cap in-memory `.log` reading cleanly (e.g., streaming line scanner with generous 1MB line buffer, refusing pathological multi-gigabyte runaway TeX infinite-loop logs with a clear diagnostic rather than OOM-crashing).

### 3.5 Security Guardrails
* `-no-shell-escape` is mandatory unless `--shell-escape` or `shell_escape = true` is explicitly specified.
* Archive extraction MUST reject path traversal (`..`), absolute paths, device nodes, and symlinks resolving outside the staging root.
* Downloaded archives MUST pass SHA-256 verification before any extraction begins.

---

## 4. Definition of Done (DoD)

An autonomous agent MUST verify and pass **every** checklist item below before declaring any Epic complete:

- [ ] **Specification Compliance:** All exported types, flags, exit codes, error codes, and file schemas match `SPEC.md` exactly.
- [ ] **Zero Unapproved Dependencies:** `go.mod` contains only dependencies listed in `SPEC.md` §1.1 (`go mod tidy` produces zero diff).
- [ ] **Clean Compilation Across All OS Targets:**
  ```bash
  CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build ./cmd/recto
  CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build ./cmd/recto
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build ./cmd/recto
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/recto
  ```
- [ ] **Race-Free Test Suite:** `go test -race -count=1 ./...` passes 100% with zero skipped failures and zero flaky timing dependencies.
- [ ] **Static Analysis Clean:** `go vet ./...` (and `golangci-lint run` when installed) reports zero warnings.
- [ ] **Real-World Fixtures Verified:** New parser/resolver/engine behaviors include table-driven unit tests and mock-TeX integration tests covering both happy and failure paths.
- [ ] **No Orphaned Artifacts:** Running tests leaves zero untracked temporary files inside the repository working tree (`git status` clean of build detritus).
- [ ] **CLI Smoke Test:** Built binary executes cleanly with `--help`, `--version`, and all newly implemented subcommands.
