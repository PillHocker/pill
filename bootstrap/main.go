package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		targetLinux := runtime.GOOS == "linux"
		for i := 2; i < len(os.Args); i++ {
			a := os.Args[i]
			if a == "-o" && i+1 < len(os.Args) {
				i++
				outPath = os.Args[i]
			} else if a == "--target" && i+1 < len(os.Args) {
				i++
				targetLinux = os.Args[i] == "linux" || os.Args[i] == "x64-linux"
			} else if a == "--target=linux" || a == "--target=x64-linux" {
				targetLinux = true
			} else if a == "--target=windows" || a == "--target=x64-windows" {
				targetLinux = false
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
			ext := ".exe"
			if targetLinux {
				ext = ""
			}
			if mode == "run" {
				outPath = filepath.Join(os.TempDir(), base+ext)
			} else {
				outPath = base + ext
			}
		}
		if err := compileFileTarget(inputPath, outPath, targetLinux); err != nil {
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
	return compileFileTarget(inputPath, outPath, false)
}

func compileFileTarget(inputPath, outPath string, targetLinux bool) error {
	prog, err := LoadProgramTarget(inputPath, targetLinux)
	if err != nil {
		return err
	}
	checker, err := CheckProgram(prog)
	if err != nil {
		return err
	}
	if targetLinux {
		return CompileToELF(prog, checker, outPath)
	}
	return CompileToPE(prog, checker, outPath)
}

func usage() {
	fmt.Fprintln(os.Stderr, "pill0 — Stage-0 bootstrap compiler for Pill-0 (PE32+ / ELF64 x86-64)")
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  pill0 build [--target windows|linux] <file.pill> [-o <output>]")
	fmt.Fprintln(os.Stderr, "  pill0 run   [--target windows|linux] <file.pill> [-- <args...>]")
}
