package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCImportHeader(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	header := `/* Test C99 header imported directly by Pill */
#pragma once
#include <stdint.h>

typedef uint32_t my_u32;

enum Mode {
    MODE_OFF = 0,
    MODE_ON = 7,
    MODE_MAX
};

typedef struct {
    int64_t x;
    int64_t y;
} CPoint;

extern int abs(int n);
extern size_t strlen(const char *s);
`
	if err := os.WriteFile(filepath.Join(dir, "demo.h"), []byte(header), 0644); err != nil {
		t.Fatal(err)
	}

	src := `import c "demo.h" from "msvcrt.dll"

fn main() -> i32 {
    let p = CPoint { x: 10, y: 20 }
    if p.x + p.y != 30 { return 1 }
    if MODE_ON() != 7 { return 2 }
    if MODE_MAX() != 8 { return 3 }
    if unsafe { abs(-123) } != 123 { return 4 }
    let s = "hello pill"
    if unsafe { strlen(s.ptr) } != 10 { return 5 }
    return 0
}
`
	srcPath := filepath.Join(dir, "use_c.pill")
	exePath := filepath.Join(dir, "use_c.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("build with import c failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("run with import c failed: %v\n%s", err, string(out))
	}
}
