package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDwarfDebugLineElf64(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@noinline
fn helper_fn(x: i64) -> i64 {
    return x * 3 + 1
}

fn main() -> i32 {
    let v = helper_fn(14)
    return i32(v)
}
`
	srcPath := filepath.Join(dir, "dbg_demo.pill")
	elfPath := filepath.Join(dir, "dbg_demo.elf")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", "--target=linux", "-g", srcPath, "-o", elfPath).CombinedOutput(); err != nil {
		t.Fatalf("build -g --target=linux failed: %v\n%s", err, string(out))
	}

	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available to verify with readelf")
	}
	wslElfBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(elfPath, "\\", "/")).Output()
	if err != nil {
		t.Skip("wsl not responding")
	}
	wslElf := strings.TrimSpace(string(wslElfBytes))

	// 1. Run binary and verify exit code = 43
	rcCmd := exec.Command("wsl", "bash", "-s")
	rcCmd.Stdin = strings.NewReader("cp '" + wslElf + "' /tmp/pill_dbg_demo.elf && chmod +x /tmp/pill_dbg_demo.elf && /tmp/pill_dbg_demo.elf; echo EXIT=$?\n")
	rcOut, _ := rcCmd.CombinedOutput()
	if !strings.Contains(string(rcOut), "EXIT=43") {
		t.Fatalf("expected EXIT=43 from debug ELF, got:\n%s", string(rcOut))
	}

	// 2. Verify readelf --debug-dump=decodedline and -s show helper_fn, main, and line numbers
	reCmd := exec.Command("wsl", "bash", "-s")
	reCmd.Stdin = strings.NewReader("readelf -s /tmp/pill_dbg_demo.elf && readelf --debug-dump=decodedline /tmp/pill_dbg_demo.elf\n")
	reOut, err := reCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("readelf failed: %v\n%s", err, string(reOut))
	}
	text := string(reOut)
	for _, want := range []string{"helper_fn", "main", "dbg_demo.pill", "2", "6"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in readelf output, got:\n%s", want, text)
		}
	}
}
