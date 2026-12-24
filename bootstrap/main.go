package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "build", "run":
		mode := os.Args[1]
		var inputPath, outPath string
		var runArgs []string
		for i := 2; i < len(os.Args); i++ {
			a := os.Args[i]
			if a == "-o" && i+1 < len(os.Args) {
				i++
				outPath = os.Args[i]
			} else if a == "--" {
				runArgs = os.Args[i+1:]
				break
			} else if inputPath == "" {
				inputPath = a
			} else {
				runArgs = append(runArgs, a)
			}
		}
		if inputPath == "" {
			usage()
			os.Exit(2)
		}
		if outPath == "" {
			base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
			if mode == "run" {
				outPath = filepath.Join(os.TempDir(), base+".exe")
			} else {
				outPath = base + ".exe"
			}
		}
		if err := compileFile(inputPath, outPath); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		if mode == "run" {
			cmd := exec.Command(outPath, runArgs...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			cmd.Stdin = os.Stdin
			if err := cmd.Run(); err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					os.Exit(ee.ExitCode())
				}
				fmt.Fprintf(os.Stderr, "run error: %v\n", err)
				os.Exit(1)
			}
		}
	default:
		usage()
		os.Exit(2)
	}
}

func compileFile(inputPath, outPath string) error {
	prog, err := LoadProgram(inputPath)
	if err != nil {
		return err
	}
	checker, err := CheckProgram(prog)
	if err != nil {
		return err
	}
	return CompileToPE(prog, checker, outPath)
}

func usage() {
	fmt.Fprintln(os.Stderr, "pill0 — Stage-0 bootstrap compiler for Pill-0 (PE32+ x86-64)")
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  pill0 build <file.pill> [-o <output.exe>]")
	fmt.Fprintln(os.Stderr, "  pill0 run   <file.pill> [-- <args...>]")
}
