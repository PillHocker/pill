package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	wslCheckOnce sync.Once
	wslReady     bool
)

func wslAvailable() bool {
	wslCheckOnce.Do(func() {
		if _, err := exec.LookPath("wsl"); err != nil {
			return
		}
		if err := exec.Command("wsl", "sh", "-c", "exit 0").Run(); err == nil {
			wslReady = true
		}
	})
	return wslReady
}

func runLinuxElfResolved(t *testing.T, elfPath string) (int, string) {
	t.Helper()
	abs, err := filepath.Abs(elfPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(abs) < 3 || abs[1] != ':' {
		t.Fatalf("unexpected non-drive Windows path: %s", abs)
	}
	wslPath := "/mnt/" + strings.ToLower(abs[:1]) + filepath.ToSlash(abs[2:])
	script := fmt.Sprintf("f=$(mktemp)\ncp %q \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\necho RC=$rc\n", wslPath)
	cmd := exec.Command("wsl", "bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wsl run failed: %v\n%s", err, string(out))
	}
	text := string(out)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "RC=") {
			var rc int
			if _, serr := fmt.Sscanf(line[3:], "%d", &rc); serr == nil {
				return rc, text
			}
		}
	}
	t.Fatalf("missing RC= in WSL output: %q", text)
	return -1, text
}

func TestStage3CoreStdlibWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.base64 { * }
import std.core.os { * }
import std.hash { * }
import std.hex { * }
import std.map { Map }
import std.mem { * }
import std.set { Set }
import std.sort { * }
import std.string { * }
import std.vec { Vec }

struct DropTracker {
    pub id: i64,
    pub counter: *mut i64,
}

impl Drop for DropTracker {
    fn drop(sink self) {
        unsafe { *self.counter = *self.counter + 1 }
    }
}

struct StableItem {
    pub key: i64,
    pub seq: i64,
}

impl Ord for StableItem {
    fn cmp(self: let Self, other: let Self) -> i32 {
        if self.key < other.key { return -1 }
        if self.key > other.key { return 1 }
        return 0
    }
}

fn check_vec_drop(counter: *mut i64) -> i32 {
    var v = Vec[DropTracker].new()
    v.push(DropTracker { id: 1, counter: counter })
    v.push(DropTracker { id: 2, counter: counter })
    v.push(DropTracker { id: 3, counter: counter })
    v.push(DropTracker { id: 4, counter: counter })
    v.push(DropTracker { id: 5, counter: counter })
    v.push(DropTracker { id: 6, counter: counter })
    v.push(DropTracker { id: 7, counter: counter })
    v.push(DropTracker { id: 8, counter: counter })
    v.push(DropTracker { id: 9, counter: counter }) // triggers grow (must NOT drop moved items)
    if v.len() != 9 { return 1 }
    return 0
}

fn check_vec_strings() -> i32 {
    var vs = Vec[String].new()
    vs.push(String.from_bytes("one"))
    vs.push(String.from_bytes("two"))
    vs.push(String.from_bytes("three"))
    vs.set(1, String.from_bytes("TWO"))
    match vs.pop() {
        Some(s) => { if s.as_bytes() != "three" { return 1 } },
        None => { return 2 },
    }
    if vs.len() != 2 { return 3 }
    vs.clear()
    if not vs.is_empty() { return 4 }
    return 0
}

fn check_test_alloc() -> i32 {
    var ta = TestAllocator.new()
    let p1 = ta.alloc(100, 8)
    let p2 = ta.alloc(256, 16)
    if (p1 as usize) == 0 or (p2 as usize) == 0 { return 1 }
    if ta.live_count() != 2 or ta.live_bytes() != 356 or ta.peak_bytes() != 356 { return 2 }
    if not ta.free(p1, 100, 8) { return 3 }
    if ta.free(p1, 100, 8) { return 4 } // double free caught safely
    if ta.double_free_count() != 1 { return 5 }
    if ta.free(unsafe { 0 as *mut u8 }, 8, 8) { return 6 }
    if ta.invalid_free_count() != 1 { return 7 }
    if not ta.has_leaks() { return 8 }
    if not ta.free(p2, 256, 16) { return 9 }
    if ta.has_leaks() or ta.peak_bytes() != 356 { return 10 }
    let pg = page_alloc(5000)
    if (pg as usize) == 0 { return 11 }
    unsafe { pg[4999] = 0x5A }
    page_free(pg, 5000)
    return 0
}

fn check_strings_utf8() -> i32 {
    if not utf8_valid("") or not utf8_valid("ASCII 123") { return 1 }
    let valid4: [u8; 4] = [0xF0, 0x9F, 0x8C, 0x8D] // U+1F30D
    if not utf8_valid(valid4[0..4]) or utf8_char_count(valid4[0..4]) != 1 { return 2 }
    let surr: [u8; 3] = [0xED, 0xA0, 0x80]
    if utf8_valid(surr[0..3]) { return 3 }
    let over: [u8; 2] = [0xC0, 0xAF]
    if utf8_valid(over[0..2]) { return 4 }
    let too_hi: [u8; 4] = [0xF4, 0x90, 0x80, 0x80]
    if utf8_valid(too_hi[0..4]) { return 5 }
    let e0_bad: [u8; 3] = [0xE0, 0x80, 0xAF]
    if utf8_valid(e0_bad[0..3]) { return 6 }
    let trunc: [u8; 2] = [0xE2, 0x82]
    if utf8_valid(trunc[0..2]) { return 7 }

    if str_find("abracadabra", "cada") != 4 { return 8 }
    if str_find("abracadabra", "xyz") != -1 { return 9 }
    if str_rfind("abracadabra", "abra") != 7 { return 10 }
    if not str_starts_with("pill", "pi") or not str_ends_with("pill", "ll") { return 11 }
    if str_trim("  hi\t\r\n") != "hi" { return 12 }
    let rep = str_replace("a-b-c", "-", "::")
    if rep.as_bytes() != "a::b::c" { return 13 }
    let lo = str_to_lower("PiLL 0.3")
    let up = str_to_upper("PiLL 0.3")
    if lo.as_bytes() != "pill 0.3" or up.as_bytes() != "PILL 0.3" { return 14 }
    var parts: [[u8]; 3] = ["x", "y", "z"]
    let joined = str_join(parts[0..3], ", ")
    if joined.as_bytes() != "x, y, z" { return 15 }

    var sc: usize = 0
    for tok in str_split("one,,two,three", ",") {
        if sc == 0 and tok != "one" { return 16 }
        if sc == 1 and tok != "" { return 17 }
        if sc == 2 and tok != "two" { return 18 }
        if sc == 3 and tok != "three" { return 19 }
        sc += 1
    }
    if sc != 4 { return 20 }

    var lc: usize = 0
    for ln in str_lines("a\r\nb\nc\n") {
        if lc == 0 and ln != "a" { return 21 }
        if lc == 1 and ln != "b" { return 22 }
        if lc == 2 and ln != "c" { return 23 }
        lc += 1
    }
    if lc != 3 { return 24 }
    return 0
}

fn check_map_set() -> i32 {
    var m1 = Map[String, i64].new()
    var m2 = Map[String, i64].new()
    if m1.seed_val() == 0 or m2.seed_val() == 0 { return 1 }
    if m1.seed_val() == m2.seed_val() { return 2 }

    var i: i64 = 0
    while i < 80 {
        var k = String.from_bytes("k")
        k.push_byte(u8(33 + (i % 90)))
        m1.insert(k, i * 3)
        i += 1
    }
    if m1.len() != 80 { return 3 }
    var rk = String.from_bytes("k")
    rk.push_byte(u8(33 + 10))
    if not m1.remove(rk) or m1.contains(String.from_bytes("k+")) { return 4 }
    if m1.len() != 79 { return 5 }

    var st = Set[i64].new()
    if not st.insert(10) or st.insert(10) or not st.insert(20) { return 6 }
    if st.len() != 2 or not st.contains(10) or not st.remove(10) or st.contains(10) { return 7 }
    st.clear()
    if not st.is_empty() { return 8 }
    return 0
}

fn check_sort() -> i32 {
    // Sorted, reversed, all-equal, and organ-pipe inputs
    var sorted_a: [i64; 64] = [0; 64]
    var rev_a: [i64; 64] = [0; 64]
    var eq_a: [i64; 64] = [7; 64]
    var pipe_a: [i64; 64] = [0; 64]
    var i: usize = 0
    while i < 64 {
        sorted_a[i] = i64(i)
        rev_a[i] = i64(63 - i)
        if i < 32 { pipe_a[i] = i64(i) } else { pipe_a[i] = i64(63 - i) }
        i += 1
    }
    var s1 = sorted_a[0..64]; sort_slice(inout s1); if not is_sorted(s1) { return 1 }
    var s2 = rev_a[0..64]; sort_slice(inout s2); if not is_sorted(s2) or s2[0] != 0 or s2[63] != 63 { return 2 }
    var s3 = eq_a[0..64]; sort_slice(inout s3); if not is_sorted(s3) or s3[32] != 7 { return 3 }
    var s4 = pipe_a[0..64]; sort_slice(inout s4); if not is_sorted(s4) or s4[0] != 0 or s4[63] != 31 { return 4 }
    match binary_search(s2, 42) {
        Some(idx) => { if idx != 42 { return 5 } },
        None => { return 5 },
    }
    match binary_search(s2, 999) {
        Some(_x) => { return 6 },
        None => {},
    }

    // Stability check: equal keys must preserve original seq order
    var items: [StableItem; 8] = [
        StableItem { key: 2, seq: 0 },
        StableItem { key: 1, seq: 1 },
        StableItem { key: 2, seq: 2 },
        StableItem { key: 3, seq: 3 },
        StableItem { key: 1, seq: 4 },
        StableItem { key: 2, seq: 5 },
        StableItem { key: 1, seq: 6 },
        StableItem { key: 3, seq: 7 },
    ]
    var isl = items[0..8]
    stable_sort_slice(inout isl)
    if isl[0].seq != 1 or isl[1].seq != 4 or isl[2].seq != 6 { return 7 }
    if isl[3].seq != 0 or isl[4].seq != 2 or isl[5].seq != 5 { return 8 }
    if isl[6].seq != 3 or isl[7].seq != 7 { return 9 }
    return 0
}

fn check_codecs_hashes() -> i32 {
    if hex_encode("Pill").as_bytes() != "50696c6c" { return 1 }
    if hex_encode_upper("Pill").as_bytes() != "50696C6C" { return 2 }
    match hex_decode("50696c6c") {
        Ok(b) => { if b.len() != 4 or b[0] != b'P' or b[3] != b'l' { return 3 } },
        Err(_e) => { return 3 },
    }
    match hex_decode("0g") {
        Ok(_x) => { return 4 },
        Err(e) => { if e.offset != 1 { return 4 } },
    }
    match hex_decode("abc") {
        Ok(_x) => { return 5 },
        Err(e) => { if e.offset != 3 { return 5 } },
    }

    if base64_encode("").as_bytes() != "" { return 6 }
    if base64_encode("f").as_bytes() != "Zg==" { return 7 }
    if base64_encode("fo").as_bytes() != "Zm8=" { return 8 }
    if base64_encode("foobar").as_bytes() != "Zm9vYmFy" { return 9 }
    let raw_url: [u8; 3] = [0xFB, 0xEF, 0xFF]
    if base64_url_encode(raw_url[0..3]).as_bytes() != "--__" { return 10 }
    match base64_url_decode("--__") {
        Ok(d) => { if d.len() != 3 or d[0] != 0xFB or d[2] != 0xFF { return 11 } },
        Err(_e) => { return 11 },
    }
    match base64_decode("AB==") { // non-canonical trailing pad bits
        Ok(_x) => { return 12 },
        Err(e) => { if e.offset != 1 { return 12 } },
    }
    match base64_decode("Zm==Zm9v") {
        Ok(_x) => { return 13 },
        Err(e) => { if e.offset != 2 { return 13 } },
    }

    if crc32("123456789") != 0xCBF43926 { return 14 }
    if xxhash64("", 0) != 0xef46db3751d8e999 { return 15 }
    if xxhash64("a", 0) != 0xd24ec4f1a98c6e5b { return 16 }
    if xxhash64("abc", 0) != 0x44bc2cf5ad770999 { return 17 }
    var buf64: [u8; 64] = [0; 64]
    var i: usize = 0
    while i < 64 { buf64[i] = u8(i); i += 1 }
    if xxhash64(buf64[0..64], 0) != 0xf7c67301db6713f0 { return 18 }
    if xxhash64(buf64[0..64], 0x9E3779B185EBCA87) != 0x2006c268b7d34f54 { return 19 }

    let dig = sha256("abc")
    let hx = hex_encode(dig[0..32])
    if hx.as_bytes() != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" { return 20 }
    return 0
}

fn main() -> i32 {
    var drops: i64 = 0
    let r1 = check_vec_drop(&drops)
    if r1 != 0 { return 10 + r1 }
    if drops != 9 { return 19 }

    let r2 = check_vec_strings()
    if r2 != 0 { return 20 + r2 }

    let r3 = check_test_alloc()
    if r3 != 0 { return 30 + r3 }

    let r4 = check_strings_utf8()
    if r4 != 0 { return 40 + r4 }

    let r5 = check_map_set()
    if r5 != 0 { return 70 + r5 }

    let r6 = check_sort()
    if r6 != 0 { return 80 + r6 }

    let r7 = check_codecs_hashes()
    if r7 != 0 { return 90 + r7 }

    let t0 = os_monotonic_ns()
    os_sleep_ms(2)
    let t1 = os_monotonic_ns()
    if t1 < t0 { return 120 }

    var secs: i64 = 0
    var nsec: i32 = 0
    os_utc_secs_ns(inout secs, inout nsec)
    if secs < 1700000000 { return 121 }
    return 0
}
`
	srcPath := filepath.Join(dir, "main.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Windows MIR
	winBin := filepath.Join(dir, "s3_win.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("windows MIR build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winBin).CombinedOutput(); err != nil {
		t.Fatalf("windows MIR run failed: %v\n%s", err, string(out))
	}

	// 2. Windows --check-memory
	winChk := filepath.Join(dir, "s3_win_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", winChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("windows --check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("windows --check-memory run failed: %v\n%s", err, string(out))
	}

	if !wslAvailable() {
		t.Log("WSL not available; skipping Linux runs")
		return
	}

	// 3. Linux ELF64
	linBin := filepath.Join(dir, "s3_lin")
	cmd = exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("linux build failed: %v\n%s", err, string(out))
	}
	if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
		t.Fatalf("linux run exited %d (output: %s)", rc, out)
	}

	// 4. Linux --check-memory
	linChk := filepath.Join(dir, "s3_lin_chk")
	cmd = exec.Command(pillc, "build", "--target=linux", "--check-memory", srcPath, "-o", linChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("linux --check-memory build failed: %v\n%s", err, string(out))
	}
	if rc, out := runLinuxElfResolved(t, linChk); rc != 0 {
		t.Fatalf("linux --check-memory run exited %d (output: %s)", rc, out)
	}
}

func TestStage3EmptyBinaryUnder16KB(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	srcPath := filepath.Join(dir, "empty.pill")
	if err := os.WriteFile(srcPath, []byte("fn main() -> i32 { return 0 }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	winBin := filepath.Join(dir, "empty.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("empty win build failed: %v\n%s", err, string(out))
	}
	fi, err := os.Stat(winBin)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() >= 16384 {
		t.Fatalf("empty Windows binary too large: %d bytes (limit < 16384)", fi.Size())
	}

	linBin := filepath.Join(dir, "empty_lin")
	cmd = exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("empty linux build failed: %v\n%s", err, string(out))
	}
	lfi, err := os.Stat(linBin)
	if err != nil {
		t.Fatal(err)
	}
	if lfi.Size() >= 16384 {
		t.Fatalf("empty Linux binary too large: %d bytes (limit < 16384)", lfi.Size())
	}
	t.Logf("empty binary sizes: windows=%d bytes, linux=%d bytes", fi.Size(), lfi.Size())
}
