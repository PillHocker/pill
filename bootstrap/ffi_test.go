package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDynamicMultiDLLCABIFFI(t *testing.T) {
	s1 := buildCompilerBinary(t)
	entry, err := filepath.Abs(filepath.Join("..", "compiler", "main.pill"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s2mir := filepath.Join(dir, "pillc_mir.exe")
	if out, err := exec.Command(s1, "build", "--mir", entry, "-o", s2mir).CombinedOutput(); err != nil {
		t.Fatalf("S1 build --mir failed: %v\n%s", err, string(out))
	}

	src := `extern "kernel32.dll" fn GetTickCount64() -> u64
extern "msvcrt.dll" fn strlen(s: *u8) -> usize
extern "C" from "msvcrt.dll" fn abs(x: i32) -> i32
extern "C" from "msvcrt.dll" fn sqrt(x: f64) -> f64
extern "C" from "msvcrt.dll" fn pow(x: f64, y: f64) -> f64

fn main() -> i32 {
    unsafe {
        var score: i32 = 0
        if GetTickCount64() > 0 { score += 1 }
        let s = "hello pill ffi\0"
        if strlen(s.ptr) == 14 { score += 2 }
        if abs(-42) == 42 { score += 4 }
        let r = sqrt(16.0)
        if r == 4.0 { score += 8 }
        let p = pow(2.0, 10.0)
        if p == 1024.0 { score += 16 }
        if score == 31 { return 0 }
        return score
    }
}
`
	srcPath := filepath.Join(dir, "ffi_multi.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []struct {
		name string
		exe  string
		args []string
	}{
		{"AST", s1, []string{"build", "--ast", srcPath}},
		{"MIR", s2mir, []string{"build", srcPath}},
	} {
		outExe := filepath.Join(dir, "ffi_"+mode.name+".exe")
		cmdArgs := append(mode.args, "-o", outExe)
		if out, err := exec.Command(mode.exe, cmdArgs...).CombinedOutput(); err != nil {
			t.Fatalf("%s build ffi_multi.pill failed: %v\n%s", mode.name, err, string(out))
		}
		if out, err := exec.Command(outExe).CombinedOutput(); err != nil {
			t.Fatalf("%s ffi_multi.exe failed: %v\n%s", mode.name, err, string(out))
		}
		fi, err := os.Stat(outExe)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s dynamic multi-DLL FFI PASS (%d B)", mode.name, fi.Size())
	}
}
