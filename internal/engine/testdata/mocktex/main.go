package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	exeName := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	scenario := os.Getenv("RECTO_MOCK_SCENARIO")
	stateDir := os.Getenv("RECTO_MOCK_STATE_DIR")

	switch exeName {
	case "biber":
		runBiber(os.Args[1:])
	case "bibtex":
		runBibtex(os.Args[1:])
	case "makeindex":
		runMakeindex(os.Args[1:])
	case "tlmgr":
		runTlmgr(stateDir, os.Args[1:])
	case "luaotfload-tool":
		runLuaotfload(stateDir, os.Args[1:])
	default:
		runLuaLaTeX(scenario, stateDir, os.Args[1:])
	}
}

func runTlmgr(stateDir string, args []string) {
	if len(args) == 0 {
		return
	}
	installedDir := filepath.Join(stateDir, "installed")
	_ = os.MkdirAll(installedDir, 0o750)

	switch args[0] {
	case "install":
		for _, pkg := range args[1:] {
			if strings.HasPrefix(pkg, "-") {
				continue
			}
			writeFile(filepath.Join(installedDir, pkg), "installed\n")
		}
	case "remove":
		for _, pkg := range args[1:] {
			_ = os.Remove(filepath.Join(installedDir, pkg))
		}
	case "list":
		entries, err := os.ReadDir(installedDir)
		if err == nil {
			for _, e := range entries {
				fmt.Printf("i %s: mock package\n", e.Name())
			}
		}
	case "info":
		pkg := args[len(args)-1]
		fmt.Printf("package:     %s\n", pkg)
		fmt.Println("installed:   Yes")
		fmt.Println("revision:    73501")
		if pkg == "libertinus-fonts" {
			fmt.Println("  texmf-dist/fonts/opentype/public/libertinus-fonts/LibertinusSerif-Regular.otf")
		} else {
			fmt.Printf("  texmf-dist/tex/latex/%s/%s.sty\n", pkg, pkg)
		}
	case "search":
		// Return empty for unknown typos; return match for known test queries.
		query := args[len(args)-1]
		if strings.Contains(query, "siunitx") {
			fmt.Println("siunitx:\n\ttexmf-dist/tex/latex/siunitx/siunitx.sty")
		}
	}
}

func runLuaotfload(stateDir string, args []string) {
	for _, a := range args {
		if a == "--update" {
			writeFile(filepath.Join(stateDir, "font_db_updated"), "1\n")
		}
	}
}

func runBiber(args []string) {
	outDir := "."
	job := "main"
	for _, a := range args {
		if strings.HasPrefix(a, "--output-directory=") {
			outDir = strings.TrimPrefix(a, "--output-directory=")
		} else if !strings.HasPrefix(a, "-") {
			job = a
		}
	}
	writeFile(filepath.Join(outDir, job+".bbl"), "% biber bbl v1\n")
	writeFile(filepath.Join(outDir, job+".blg"), "INFO - Output to "+job+".bbl\n")
}

func runBibtex(args []string) {
	job := "main"
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			job = strings.TrimSuffix(a, ".aux")
		}
	}
	writeFile(job+".bbl", "\\begin{thebibliography}{1}\\bibitem{k1} Title\\end{thebibliography}\n")
	writeFile(job+".blg", "You've used 1 entry\n")
}

func runMakeindex(args []string) {
	idx := "main.idx"
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			idx = a
		}
	}
	job := strings.TrimSuffix(idx, ".idx")
	writeFile(job+".ind", "\\begin{theindex}\\item TeX, 1\\end{theindex}\n")
	writeFile(job+".ilg", "Output written in "+job+".ind.\n")
}

func runLuaLaTeX(scenario, stateDir string, args []string) {
	if scenario == "sleep" {
		if os.Getenv("RECTO_MOCK_CHILD") != "1" {
			// #nosec G204 -- mock shim spawns itself to test tree termination.
			child := exec.Command(os.Args[0], args...)
			child.Env = append(os.Environ(), "RECTO_MOCK_CHILD=1")
			_ = child.Start()
		}
		time.Sleep(60 * time.Second)
		return
	}

	outDir := "."
	job := "main"
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "-output-directory="):
			outDir = strings.TrimPrefix(a, "-output-directory=")
		case strings.HasPrefix(a, "-jobname="):
			job = strings.TrimPrefix(a, "-jobname=")
		}
	}

	pass := nextPassCounter(stateDir)
	auxPath := filepath.Join(outDir, job+".aux")
	flsPath := filepath.Join(outDir, job+".fls")
	logPath := filepath.Join(outDir, job+".log")
	pdfPath := filepath.Join(outDir, job+".pdf")
	syncPath := filepath.Join(outDir, job+".synctex.gz")

	var flsLines []string
	flsLines = append(flsLines, "OUTPUT "+auxPath)
	logMsg := "Output written on " + job + ".pdf (1 page, 1024 bytes).\n"

	switch scenario {
	case "1-pass":
		writeFile(auxPath, "\\relax \n")
	case "3-pass-toc":
		tocPath := filepath.Join(outDir, job+".toc")
		flsLines = append(flsLines, "OUTPUT "+tocPath)
		writeFile(auxPath, "\\relax \n\\newlabel{sec:1}{{1}{1}}\n")
		if pass == 1 {
			writeFile(tocPath, "\\contentsline {section}{Intro}{1}{}\n")
			logMsg = "LaTeX Warning: Label(s) may have changed. Rerun to get cross-references right.\n" + logMsg
		} else {
			writeFile(tocPath, "\\contentsline {section}{Intro}{2}{}\n")
		}
	case "biber-cycle":
		bcfPath := filepath.Join(outDir, job+".bcf")
		bblPath := filepath.Join(outDir, job+".bbl")
		flsLines = append(flsLines, "OUTPUT "+bcfPath)
		writeFile(auxPath, "\\relax \n\\abx@aux@cite{k1}\n")
		writeFile(bcfPath, "<bcf:bibdata><bcf:datasource>refs.bib</bcf:datasource></bcf:bibdata><bcf:citekey>k1</bcf:citekey>\n")
		if _, err := os.Stat(bblPath); err != nil {
			logMsg = "Package biblatex Warning: Please (re)run Biber on the file:\n(biblatex)                " + job + "\n" + logMsg
		} else {
			flsLines = append(flsLines, "OUTPUT "+bblPath)
			logMsg = "Output written on " + job + ".pdf (3 pages, 2048 bytes).\n"
		}
	case "bibtex-cycle":
		bblPath := filepath.Join(outDir, job+".bbl")
		writeFile(auxPath, "\\citation{k1}\n\\bibdata{refs}\n\\bibstyle{plain}\n")
		if _, err := os.Stat(bblPath); err == nil {
			flsLines = append(flsLines, "OUTPUT "+bblPath)
		}
	case "makeindex-cycle":
		idxPath := filepath.Join(outDir, job+".idx")
		indPath := filepath.Join(outDir, job+".ind")
		flsLines = append(flsLines, "OUTPUT "+idxPath)
		writeFile(auxPath, "\\relax \n")
		writeFile(idxPath, "\\indexentry{TeX}{1}\n")
		if _, err := os.Stat(indPath); err == nil {
			flsLines = append(flsLines, "OUTPUT "+indPath)
		}
	case "subdir-include":
		subAux := filepath.Join(outDir, "chapters", "a.aux")
		if _, err := os.Stat(filepath.Dir(subAux)); err != nil {
			writeFile(logPath, "! I can't write on file `chapters/a.aux'.\n")
			os.Exit(1)
		}
		writeFile(auxPath, "\\relax \n\\@input{chapters/a.aux}\n")
		writeFile(subAux, "\\relax \n")
		flsLines = append(flsLines, "OUTPUT "+subAux)
	case "oscillate":
		if pass%2 == 1 {
			writeFile(auxPath, "\\newlabel{p}{{1}{1}}\n")
		} else {
			writeFile(auxPath, "\\newlabel{p}{{1}{2}}\n")
		}
	case "never-converge":
		writeFile(auxPath, fmt.Sprintf("\\newlabel{p}{{1}{%d}}\n", pass))
	case "tex-error":
		writeFile(logPath, "./main.tex:3: Undefined control sequence.\nl.3 \\badcmd\n           {}\n!  ==> Fatal error occurred, no output PDF file produced!\n")
		os.Exit(1)
	case "strict-warning":
		writeFile(auxPath, "\\relax \n")
		logMsg = "Overfull \\hbox (5.0pt too wide) in paragraph at lines 4--4\n" + logMsg
	case "missing-sty":
		if _, err := os.Stat(filepath.Join(stateDir, "installed", "pgf")); err != nil {
			writeFile(logPath, "./main.tex:2: LaTeX Error: File `tikz.sty' not found.\nl.2 \\usepackage{tikz}\n!  ==> Fatal error occurred, no output PDF file produced!\n")
			os.Exit(1)
		}
		writeFile(auxPath, "\\relax \n")
	case "missing-font":
		_, pkgErr := os.Stat(filepath.Join(stateDir, "installed", "libertinus-fonts"))
		_, dbErr := os.Stat(filepath.Join(stateDir, "font_db_updated"))
		if pkgErr != nil || dbErr != nil {
			writeFile(logPath, "! Package fontspec Error: The font \"Libertinus Serif\" cannot be found.\nl.2 \\setmainfont{Libertinus Serif}\n!  ==> Fatal error occurred, no output PDF file produced!\n")
			os.Exit(1)
		}
		writeFile(auxPath, "\\relax \n")
	case "missing-typo":
		writeFile(logPath, "./main.tex:2: LaTeX Error: File `mytypo_nonexistent.sty' not found.\nl.2 \\usepackage{mytypo_nonexistent}\n!  ==> Fatal error occurred, no output PDF file produced!\n")
		os.Exit(1)
	default:
		writeFile(auxPath, "\\relax \n")
	}

	writeFile(flsPath, strings.Join(flsLines, "\n")+"\n")
	writeFile(logPath, logMsg)
	writeFile(pdfPath, "%PDF-1.5 mock pass="+strconv.Itoa(pass)+"\n")
	writeFile(syncPath, "SyncTeX Version:1\n")
}

func nextPassCounter(stateDir string) int {
	if stateDir == "" {
		return 1
	}
	counterPath := filepath.Join(stateDir, "pass.count")
	n := 0
	// #nosec G304 -- test mock state counter file.
	if raw, err := os.ReadFile(filepath.Clean(counterPath)); err == nil {
		if parsed, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil {
			n = parsed
		}
	}
	n++
	writeFile(counterPath, strconv.Itoa(n))
	return n
}

func writeFile(p, content string) {
	// #nosec G304 -- mock shim writes to output-directory or state dir.
	if err := os.WriteFile(filepath.Clean(p), []byte(content), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "mocktex write %s: %v\n", p, err)
		os.Exit(2)
	}
}
