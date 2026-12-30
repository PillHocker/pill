package main

import (
	"bufio"
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLinuxELF64Backend(t *testing.T) {
	s1 := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn write(fd: i32, buf: *u8, len: usize) -> i64

fn fib(n: i64) -> i64 {
    if n <= 1 { return n }
    return fib(n - 1) + fib(n - 2)
}

fn main() -> i32 {
    unsafe {
        let msg = "hello linux elf64\n"
        let _w = write(1, msg.ptr, msg.len)
        var x: i64 = 0xFF
        x &= 0x0F
        x |= 0x20
        x ^= 0x05
        // 15 | 32 = 47; 47 ^ 5 = 42
        var y = fib(10) // 55
        y %= 100
        if x == 42 and y == 55 {
            return 42
        }
        return 1
    }
}
`
	srcPath := filepath.Join(dir, "linux_hello.pill")
	elfPath := filepath.Join(dir, "linux_hello")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s1, "build", "--target", "linux", srcPath, "-o", elfPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target linux failed: %v\n%s", err, string(out))
	}

	// 1. Validate ELF64 binary structure with Go's standard debug/elf parser
	ef, err := elf.Open(elfPath)
	if err != nil {
		t.Fatalf("invalid ELF64 output: %v", err)
	}
	defer ef.Close()
	if ef.Class != elf.ELFCLASS64 || ef.Machine != elf.EM_X86_64 || ef.Type != elf.ET_DYN {
		t.Fatalf("unexpected ELF64 header: class=%v machine=%v type=%v", ef.Class, ef.Machine, ef.Type)
	}
	if ef.Entry != 0x1000 {
		t.Fatalf("expected PIE entry 0x1000, got 0x%x", ef.Entry)
	}
	if len(ef.Progs) < 4 {
		t.Fatalf("expected >= 4 program headers (3 PT_LOAD + PT_GNU_STACK), got %d", len(ef.Progs))
	}
	hasGnuStackNX := false
	for _, p := range ef.Progs {
		if p.Type == elf.PT_LOAD && (p.Flags&elf.PF_W) != 0 && (p.Flags&elf.PF_X) != 0 {
			t.Fatalf("found W|X PT_LOAD segment: %+v", p)
		}
		if p.Type == elf.ProgType(0x6474e551) && p.Flags == (elf.PF_R|elf.PF_W) {
			hasGnuStackNX = true
		}
	}
	if !hasGnuStackNX {
		t.Fatalf("missing PT_GNU_STACK (PF_R|PF_W) header")
	}
	fi, _ := os.Stat(elfPath)
	t.Logf("ELF64 structure PASS: entry=0x%x phdrs=%d size=%d B", ef.Entry, len(ef.Progs), fi.Size())

	// 2. If WSL is installed and working, actually execute the ELF64 binary on Linux kernel!
	if _, err := exec.LookPath("wsl"); err == nil {
		wslOut, err := exec.Command("wsl", "wslpath", "-a", filepath.ToSlash(elfPath)).Output()
		if err == nil {
			wslPath := strings.TrimSpace(string(wslOut))
			// Copy to /tmp so chmod +x works cleanly regardless of drvfs mount options
			cmd := exec.Command("wsl", "sh", "-c", "cp \""+wslPath+"\" /tmp/pill_elf_test && chmod +x /tmp/pill_elf_test && /tmp/pill_elf_test")
			out, runErr := cmd.CombinedOutput()
			exitCode := 0
			if runErr != nil {
				if ee, ok := runErr.(*exec.ExitError); ok {
					exitCode = ee.ExitCode()
				} else {
					t.Skipf("WSL runtime unavailable: %v", runErr)
				}
			}
			if exitCode != 42 || string(out) != "hello linux elf64\n" {
				t.Fatalf("WSL ELF64 execution mismatch: exit=%d out=%q", exitCode, string(out))
			}
			t.Logf("WSL Linux ELF64 execution PASS: stdout=%q exit=%d", string(out), exitCode)
		} else {
			t.Logf("WSL wslpath skipped: %v", err)
		}
	}
}

func TestStdlibToolingAndErgonomics(t *testing.T) {
	s1 := buildCompilerBinary(t)
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	// 1. Test `pillc version`
	vOut, err := exec.Command(s1, "version").CombinedOutput()
	if err != nil || !strings.Contains(string(vOut), "pillc") || !strings.Contains(string(vOut), "linux elf64") {
		t.Fatalf("pillc version failed: err=%v out=%q", err, string(vOut))
	}
	t.Logf("pillc version: %s", strings.TrimSpace(string(vOut)))

	// 2. Test compound ops (%=, &=, |=, ^=) + std.core.str + std.core.math + std.core.sort + std.alloc.hashmap via `pillc run`
	src := `import std.core.str { * }
import std.core.math { * }
import std.core.sort { * }
import std.alloc.hashmap { * }

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
extern "C" fn HeapFree(hHeap: i64, dwFlags: u32, lpMem: *mut u8) -> i32

fn main() -> i32 {
    unsafe {
        var score: i32 = 0
        // str utilities
        if str_eq(str_trim("  pill lang\r\n"), "pill lang") { score += 1 }
        if str_starts_with("hello.pill", "hello") and str_ends_with("hello.pill", ".pill") { score += 2 }
        if str_contains("alpha beta gamma", "beta") and str_find_byte("abc", b'b') == 1 { score += 4 }
        if str_parse_i64("  -12345 ") == -12345 { score += 8 }
        let buf = HeapAlloc(GetProcessHeap(), 8, 32)
        let n = str_format_i64(-9876, buf, 32)
        if str_eq(make_slice(buf, n), "-9876") { score += 16 }
        HeapFree(GetProcessHeap(), 0, buf)

        // math utilities
        if gcd_i64(48, 18) == 6 and pow_i64(3, 5) == 243 and clamp_i64(99, 0, 10) == 10 { score += 32 }
        if is_pow2_usize(64) and next_pow2_usize(19) == 32 and abs_f64(-3.5) == 3.5 { score += 64 }

        // hashmap + compound bitwise/mod assignments
        var hm = map_i64_new(8)
        var k: i64 = 0
        while k < 30 {
            map_i64_set(inout hm, k * 7, k * 11)
            k += 1
        }
        var ok_map = map_i64_get(hm, 14, -1) == 22 and map_i64_get(hm, 203, -1) == 319 and map_i64_len(hm) == 30
        ok_map = ok_map and map_i64_remove(inout hm, 14) and not map_i64_contains(hm, 14) and map_i64_len(hm) == 29
        map_i64_free(sink hm)
        if ok_map { score += 128 }

        // sort & binary_search
        let arr = HeapAlloc(GetProcessHeap(), 8, 24 * 8) as *mut i64
        var si: usize = 0
        while si < 24 {
            arr[si] = i64((si * 17 + 13) % 24) - 10
            si += 1
        }
        sort_i64(arr, 24)
        var ok_sort = is_sorted_i64(arr, 24) and arr[0] == -10 and arr[23] == 13
        ok_sort = ok_sort and binary_search_i64(arr, 24, 5) == 15
        reverse_i64(arr, 24)
        ok_sort = ok_sort and arr[0] == 13 and arr[23] == -10
        HeapFree(GetProcessHeap(), 0, arr as *mut u8)
        if ok_sort { score += 256 }

        var b: i64 = 0xFF
        b &= 0x3C
        b |= 0x03
        b ^= 0x0F
        b %= 100
        // 0x3C = 60; 60|3=63; 63^15=48; 48%100=48
        if b == 48 and score == 511 {
            return 0
        }
        return score
    }
}
`
	srcPath := filepath.Join(dir, "stdlib_test.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runCmd := exec.Command(s1, "run", srcPath)
	runCmd.Dir = repoRoot
	defer os.Remove(filepath.Join(repoRoot, "__pill_run_tmp.exe"))
	if out, err := runCmd.CombinedOutput(); err != nil {
		t.Fatalf("pillc run stdlib_test.pill failed: %v\n%s", err, string(out))
	}
	t.Log("pillc run + std.core.str + std.core.math + std.core.sort + std.alloc.hashmap + compound ops PASS")
}

func sendLSP(t *testing.T, w io.Writer, body string) {
	t.Helper()
	msg := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	if _, err := io.WriteString(w, msg); err != nil {
		t.Fatalf("sendLSP write failed: %v", err)
	}
}

func readLSP(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	cl := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("readLSP header failed: %v", err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			v := strings.TrimSpace(line[len("content-length:"):])
			n, err := strconv.Atoi(v)
			if err != nil {
				t.Fatalf("bad Content-Length %q: %v", v, err)
			}
			cl = n
		}
	}
	buf := make([]byte, cl)
	if _, err := io.ReadFull(r, buf); err != nil {
		t.Fatalf("readLSP body failed: %v", err)
	}
	return string(buf)
}

func TestBuiltinLSPServer(t *testing.T) {
	s1 := buildCompilerBinary(t)
	cmd := exec.Command(s1, "lsp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start pillc lsp failed: %v", err)
	}
	exited := false
	defer func() {
		if !exited {
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	r := bufio.NewReader(stdout)

	// 1. initialize
	sendLSP(t, stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	initResp := readLSP(t, r)
	if !strings.Contains(initResp, `"pillc-lsp"`) || !strings.Contains(initResp, `"textDocumentSync":1`) {
		t.Fatalf("unexpected initialize response: %s", initResp)
	}

	// 2. didOpen with a real type error
	sendLSP(t, stdin, `{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///test.pill","languageId":"pill","version":1,"text":"fn main() -> i32 { return true }\n"}}}`)
	diagErr := readLSP(t, r)
	if !strings.Contains(diagErr, `"textDocument/publishDiagnostics"`) || !strings.Contains(diagErr, `"severity":1`) {
		t.Fatalf("expected error diagnostic, got: %s", diagErr)
	}

	// 3. didChange to valid source -> empty diagnostics
	sendLSP(t, stdin, `{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///test.pill","version":2},"contentChanges":[{"text":"fn main() -> i32 { return 0 }\n"}]}}`)
	diagOk := readLSP(t, r)
	if !strings.Contains(diagOk, `"diagnostics":[]`) {
		t.Fatalf("expected empty diagnostics after fix, got: %s", diagOk)
	}

	// 4. shutdown + exit
	sendLSP(t, stdin, `{"jsonrpc":"2.0","id":2,"method":"shutdown"}`)
	shutResp := readLSP(t, r)
	if !strings.Contains(shutResp, `"id":2`) || !strings.Contains(shutResp, `"result":null`) {
		t.Fatalf("unexpected shutdown response: %s", shutResp)
	}
	sendLSP(t, stdin, `{"jsonrpc":"2.0","method":"exit"}`)
	if err := cmd.Wait(); err != nil {
		exited = true
		t.Fatalf("pillc lsp exit failed: %v stderr=%s", err, stderr.String())
	}
	exited = true
	t.Logf("pillc lsp PASS: init=%s diagErr=%s diagOk=%s", initResp, diagErr, diagOk)
}
