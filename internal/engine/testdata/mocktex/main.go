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
	default:
		runLuaLaTeX(scenario, stateDir, os.Args[1:])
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
