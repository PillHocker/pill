package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestStdlibFsAndFmtCrossPlatform builds the exact same Pill source using
// `std.core.io`, `std.core.fs`, and `std.core.fmt` for Windows PE32+ (and
// Linux ELF64 when WSL is available) and verifies identical formatted output
// and file round-trip.
func TestStdlibFsAndFmtCrossPlatform(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	winFile := strings.ReplaceAll(filepath.Join(dir, "out_win.txt"), "\\", "/")
	makeSrc := func(outPath string) string {
		return `import std.core.io { * }
import std.core.fs { * }
import std.core.fmt { * }

fn main() -> i32 {
    var storage = "0123456789012345678901234567890123456789012345678901234567890123"
    // Use fs_write_file + fs_read_file to allocate a mutable buffer cleanly on both OSes
    if not fs_write_file("` + outPath + `", storage) { return 1 }
    let tmp = fs_read_file("` + outPath + `")
    if not tmp.ok { return 2 }

    var f = fmt_from_raw(tmp.data.ptr as *mut u8, tmp.data.len)
    fmt_str(inout f, "n=")
    fmt_i64(inout f, -42)
    fmt_str(inout f, " hex=")
    fmt_hex(inout f, 0x2a)
    fmt_str(inout f, " ok=")
    fmt_bool(inout f, true)
    fmt_str(inout f, " pi=")
    fmt_f64(inout f, 3.14159, 3)

    let text = fmt_slice(f)
    if not fs_write_file("` + outPath + `", text) { return 3 }
    fs_free_bytes(sink tmp)

    if not fs_exists("` + outPath + `") { return 4 }
    let rd = fs_read_file("` + outPath + `")
    if not rd.ok { return 5 }
    println(rd.data)
    fs_free_bytes(sink rd)
    return 0
}
`
	}

	const want = "n=-42 hex=0x2a ok=true pi=3.142"

	// 1. Windows PE32+
	srcWin := filepath.Join(dir, "cross_win.pill")
	exeWin := filepath.Join(dir, "cross_win.exe")
	if err := os.WriteFile(srcWin, []byte(makeSrc(winFile)), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "build", srcWin, "-o", exeWin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Windows build failed: %v\n%s", err, string(out))
	}
	outWin, err := exec.Command(exeWin).CombinedOutput()
	if err != nil {
		t.Fatalf("Windows run failed: %v\n%s", err, string(outWin))
	}
	if strings.TrimSpace(string(outWin)) != want {
		t.Fatalf("Windows output mismatch: want %q, got %q", want, strings.TrimSpace(string(outWin)))
	}

	// 2. Linux ELF64 (if WSL is available)
	if _, err := exec.LookPath("wsl"); err == nil {
		srcLin := filepath.Join(dir, "cross_lin.pill")
		elfLin := filepath.Join(dir, "cross_lin.elf")
		if err := os.WriteFile(srcLin, []byte(makeSrc("/tmp/pill_stdlib_cross_test.txt")), 0644); err != nil {
			t.Fatal(err)
		}
		cmdL := exec.Command(pillc, "build", "--target=linux", srcLin, "-o", elfLin)
		cmdL.Dir = root
		if out, err := cmdL.CombinedOutput(); err != nil {
			t.Fatalf("Linux build failed: %v\n%s", err, string(out))
		}
		fwd := strings.ReplaceAll(elfLin, "\\", "/")
		wslPathBytes, err := exec.Command("wsl", "wslpath", "-a", fwd).Output()
		if err == nil {
			wslElf := strings.TrimSpace(string(wslPathBytes))
			outLin, err := exec.Command("wsl", "bash", "-lc", "cp '"+wslElf+"' /tmp/pill_cross.elf && chmod +x /tmp/pill_cross.elf && /tmp/pill_cross.elf").CombinedOutput()
			if err != nil {
				t.Fatalf("Linux run failed: %v\n%s", err, string(outLin))
			}
			if strings.TrimSpace(string(outLin)) != want {
				t.Fatalf("Linux output mismatch: want %q, got %q", want, strings.TrimSpace(string(outLin)))
			}
		}
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}
