package main

import (
	"bytes"
	"compress/gzip"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runWave1Targets(t *testing.T, pillc, root, srcPath string, runAst bool) {
	t.Helper()
	dir := filepath.Dir(srcPath)
	base := strings.TrimSuffix(filepath.Base(srcPath), ".pill")

	runPillc := func(args ...string) ([]byte, error) {
		c := exec.Command(pillc, args...)
		c.Dir = root
		return c.CombinedOutput()
	}

	winExe := filepath.Join(dir, base+"_win.exe")
	if out, err := runPillc("build", srcPath, "-o", winExe); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, out)
	}

	winChk := filepath.Join(dir, base+"_chk.exe")
	if out, err := runPillc("build", "--check-memory", srcPath, "-o", winChk); err != nil {
		t.Fatalf("win --check-memory build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win --check-memory run failed: %v\n%s", err, out)
	}

	if runAst {
		winAst := filepath.Join(dir, base+"_ast.exe")
		if out, err := runPillc("build", "--ast", srcPath, "-o", winAst); err != nil {
			t.Fatalf("win --ast build failed: %v\n%s", err, out)
		}
		if out, err := exec.Command(winAst).CombinedOutput(); err != nil {
			t.Fatalf("win --ast run failed: %v\n%s", err, out)
		}
	}

	if wslAvailable() {
		linBin := filepath.Join(dir, base+"_linux")
		if out, err := runPillc("build", "--target=linux", srcPath, "-o", linBin); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exit=%d\n%s", rc, out)
		}
	} else {
		t.Logf("WSL unavailable; skipping Linux run for %s", base)
	}
}

func expectPillCheckFail(t *testing.T, pillc, root, dir, name, src, wantSubstr string) {
	t.Helper()
	p := filepath.Join(dir, name+".pill")
	if err := os.WriteFile(p, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(pillc, "check", p)
	c.Dir = root
	out, err := c.CombinedOutput()
	if err == nil {
		t.Fatalf("expected %s to fail pillc check, but it succeeded", name)
	}
	if wantSubstr != "" && !strings.Contains(string(out), wantSubstr) {
		t.Fatalf("%s: expected error containing %q, got:\n%s", name, wantSubstr, out)
	}
}

func TestWave1DeferWinLinuxAndAst(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Pure defer test (runs on Win MIR, Win --check-memory, Win --ast, and Linux ELF64).
	coreSrc := `
struct Pair {
    a: i64,
    b: i64,
}

struct Log {
    seq: i64,
}

fn push_digit(log: inout Log, d: i64) {
    log.seq = log.seq * 10 + d
}

fn ret_val_preserved(log: inout Log) -> i64 {
    var x: i64 = 42
    defer {
        x = 999
        push_digit(inout log, 1)
    }
    defer push_digit(inout log, 2)
    return x
}

fn ret_agg(log: inout Log) -> Pair {
    defer push_digit(inout log, 3)
    return Pair { a: 7, b: 11 }
}

fn try_early(log: inout Log, fail: bool) -> Result[i64, i32] {
    defer push_digit(inout log, 4)
    let r: Result[i64, i32] = if fail { Err(9) } else { Ok(5) }
    let v = r?
    defer push_digit(inout log, 5)
    return Ok(v + 1)
}

fn test_loop(log: inout Log) -> i64 {
    var acc: i64 = 0
    var i: i64 = 0
    while i < 4 {
        defer push_digit(inout log, i + 1)
        if i == 1 {
            i += 1
            continue
        }
        acc += i
        if i == 2 {
            break
        }
        i += 1
    }
    return acc
}

fn test_nested_defer(log: inout Log) {
    defer {
        defer push_digit(inout log, 9)
        push_digit(inout log, 8)
    }
    push_digit(inout log, 7)
}

fn defer(x: i32) -> i32 {
    return x + 1
}

fn test_contextual_ident() -> i32 {
    var defer: i32 = 40
    defer += 1
    return defer(defer)
}

fn main() -> i32 {
    var log = Log { seq: 0 }
    if ret_val_preserved(inout log) != 42 { return 1 }
    if log.seq != 21 { return 2 }

    log.seq = 0
    let p = ret_agg(inout log)
    if p.a != 7 or p.b != 11 or log.seq != 3 { return 3 }

    log.seq = 0
    match try_early(inout log, true) {
        Err(e) => { if e != 9 { return 4 } }
        Ok(_) => { return 5 }
    }
    if log.seq != 4 { return 6 }

    log.seq = 0
    match try_early(inout log, false) {
        Ok(v) => { if v != 6 { return 7 } }
        Err(_) => { return 8 }
    }
    if log.seq != 54 { return 9 }

    // Lexical block-exit evaluation (Zig/C++ RAII style): i+1 is evaluated when defer executes
    // (i=0 end -> 2, i=1 continue -> 3, i=2 break -> 3).
    log.seq = 0
    let acc = test_loop(inout log)
    if acc != 2 or log.seq != 233 { return 10 }

    log.seq = 0
    test_nested_defer(inout log)
    if log.seq != 789 { return 11 }

    if test_contextual_ident() != 42 { return 12 }
    return 0
}
`
	corePath := filepath.Join(dir, "defer_core.pill")
	if err := os.WriteFile(corePath, []byte(coreSrc), 0644); err != nil {
		t.Fatal(err)
	}
	runWave1Targets(t, pillc, root, corePath, true)

	// LIFO interleaving between defer and @drop (MIR + --check-memory + Linux; --ast has no RAII @drop).
	dropSrc := `
struct DropLog {
    seq: i64,
}

fn log_d(l: inout DropLog, d: i64) {
    l.seq = l.seq * 10 + d
}

struct Track {
    log: *mut DropLog,
    id: i64,
}

impl Track {
    @drop
    fn destroy(sink self) {
        unsafe {
            log_d(inout self.log[0], self.id)
        }
    }
}

fn run_order(l: inout DropLog) {
    let a = Track { log: &l, id: 1 }
    defer log_d(inout l, 2)
    let b = Track { log: &l, id: 3 }
    let _u = a.id + b.id
}

fn main() -> i32 {
    var l = DropLog { seq: 0 }
    run_order(inout l)
    if l.seq != 321 { return 1 }
    return 0
}
`
	dropPath := filepath.Join(dir, "defer_drop.pill")
	if err := os.WriteFile(dropPath, []byte(dropSrc), 0644); err != nil {
		t.Fatal(err)
	}
	runWave1Targets(t, pillc, root, dropPath, false)

	// Negative compile tests.
	expectPillCheckFail(t, pillc, root, dir, "neg_defer_ret", `fn main() -> i32 { defer { return 1 }; return 0 }`, "not allowed inside 'defer'")
	expectPillCheckFail(t, pillc, root, dir, "neg_defer_brk", `fn main() -> i32 { while true { defer { break }; break }; return 0 }`, "not allowed inside 'defer'")
	expectPillCheckFail(t, pillc, root, dir, "neg_defer_cont", `fn main() -> i32 { while true { defer { continue }; break }; return 0 }`, "not allowed inside 'defer'")
	expectPillCheckFail(t, pillc, root, dir, "neg_defer_try", `fn f() -> Result[i32, i32] { let r: Result[i32, i32] = Ok(1); defer { let _x = r? }; return Ok(0) } fn main() -> i32 { return 0 }`, "not allowed inside 'defer'")
	expectPillCheckFail(t, pillc, root, dir, "neg_defer_uam", `
struct Own { id: i32 }
impl Own { @drop fn d(sink self) {} }
fn take(x: sink Own) {}
fn main() -> i32 {
    let o = Own { id: 1 }
    defer { take(sink o) }
    take(sink o)
    return 0
}
`, "moved")
}

func TestWave1DeriveJsonWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.str { str_eq }
import std.json { * }
import std.string { String }
import std.vec { Vec }

// Declared before Address on purpose to verify order-independent nested @derive(Json).
@derive(Json)
struct User {
    name: String,
    a_i8: i8,
    a_i16: i16,
    a_i32: i32,
    a_i64: i64,
    a_isize: isize,
    a_u8: u8,
    a_u16: u16,
    a_u32: u32,
    a_u64: u64,
    a_usize: usize,
    f_32: f32,
    f_64: f64,
    active: bool,
    nick: Option[String],
    alt: Option[String],
    nums: Vec[i32],
    tags: Vec[String],
    addrs: Vec[Address],
    primary: Address,
    opt_nums: Option[Vec[i32]],
}

@derive(Json)
struct Address {
    city: String,
    zip: i32,
}

fn main() -> i32 {
    var nums = Vec[i32].new()
    nums.push(10); nums.push(-20); nums.push(30)
    var tags = Vec[String].new()
    tags.push(String.from_bytes("alpha"))
    tags.push(String.from_bytes("beta\"x"))
    var addrs = Vec[Address].new()
    addrs.push(Address { city: String.from_bytes("Tokyo"), zip: 1000001 })
    var opt_n = Vec[i32].new()
    opt_n.push(7); opt_n.push(8)

    let u = User {
        name: String.from_bytes("Ada\n\"L\""),
        a_i8: -12,
        a_i16: -1234,
        a_i32: -123456,
        a_i64: -9876543210,
        a_isize: -42,
        a_u8: 250,
        a_u16: 60000,
        a_u32: 3000000000,
        a_u64: 123456789012,
        a_usize: 99,
        f_32: 1.5,
        f_64: 3.25,
        active: true,
        nick: Some(String.from_bytes("countess")),
        alt: None,
        nums: sink nums,
        tags: sink tags,
        addrs: sink addrs,
        primary: Address { city: String.from_bytes("London"), zip: 12345 },
        opt_nums: Some(sink opt_n),
    }

    let js = u.to_json()
    let back = match User.from_json(js.as_bytes()) {
        Ok(v) => v,
        Err(_) => { return 1 },
    }
    if not str_eq(back.name.as_bytes(), "Ada\n\"L\"") { return 2 }
    if back.a_i8 != -12 or back.a_i16 != -1234 or back.a_i32 != -123456 { return 3 }
    if back.a_i64 != -9876543210 or back.a_isize != -42 { return 4 }
    if back.a_u8 != 250 or back.a_u16 != 60000 or back.a_u32 != 3000000000 { return 5 }
    if back.a_u64 != 123456789012 or back.a_usize != 99 { return 6 }
    if back.f_32 < 1.49 or back.f_32 > 1.51 or back.f_64 < 3.24 or back.f_64 > 3.26 { return 7 }
    if not back.active { return 8 }
    match back.nick {
        Some(s) => { if not str_eq(s.as_bytes(), "countess") { return 9 } }
        None => { return 10 }
    }
    match back.alt {
        None => {}
        Some(_) => { return 11 }
    }
    if back.nums.len() != 3 or back.nums.as_slice()[1] != -20 { return 12 }
    if back.tags.len() != 2 or not str_eq(back.tags.as_slice()[1].as_bytes(), "beta\"x") { return 13 }
    if back.addrs.len() != 1 or not str_eq(back.addrs.as_slice()[0].city.as_bytes(), "Tokyo") { return 14 }
    if not str_eq(back.primary.city.as_bytes(), "London") or back.primary.zip != 12345 { return 15 }
    match back.opt_nums {
        Some(v) => { if v.len() != 2 or v.as_slice()[1] != 8 { return 16 } }
        None => { return 17 }
    }

    // Missing optional field decodes as None
    match Address.from_json("{\"city\":\"Paris\",\"zip\":75001}") {
        Ok(a) => { if a.zip != 75001 { return 18 } }
        Err(_) => { return 19 }
    }
    // Missing required field fails
    match Address.from_json("{\"city\":\"Paris\"}") {
        Ok(_) => { return 20 }
        Err(_) => {}
    }
    // Wrong type fails
    match Address.from_json("{\"city\":123,\"zip\":1}") {
        Ok(_) => { return 21 }
        Err(_) => {}
    }
    // Out-of-range u8 fails
    let bad_u8 = "{\"name\":\"x\",\"a_i8\":0,\"a_i16\":0,\"a_i32\":0,\"a_i64\":0,\"a_isize\":0,\"a_u8\":300,\"a_u16\":0,\"a_u32\":0,\"a_u64\":0,\"a_usize\":0,\"f_32\":0,\"f_64\":0,\"active\":false,\"nums\":[],\"tags\":[],\"addrs\":[],\"primary\":{\"city\":\"a\",\"zip\":1}}"
    match User.from_json(bad_u8) {
        Ok(_) => { return 22 }
        Err(_) => {}
    }
    return 0
}
`
	p := filepath.Join(dir, "derive_json.pill")
	if err := os.WriteFile(p, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runWave1Targets(t, pillc, root, p, false)

	expectPillCheckFail(t, pillc, root, dir, "neg_json_no_import", `@derive(Json) struct A { x: i32 } fn main() -> i32 { return 0 }`, "JsonDoc")
	expectPillCheckFail(t, pillc, root, dir, "neg_json_bad_field", `
import std.json { * }
@derive(Json) struct Bad { p: *u8 }
fn main() -> i32 { return 0 }
`, "unsupported field type")
}

func TestWave1RwLockAndUnicodeFsWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.str { str_eq }
import std.fs { * }
import std.string { String }
import std.sync.atomic { * }
import std.sync.mutex { * }
import std.thread { * }

struct State {
    val: i64,
    writes: i64,
}

fn main() -> i32 {
    // 1. RwLock[T] concurrent readers + writers
    let rw = RwLock[State].new(State { val: 100, writes: 0 })
    let active_r = SharedAtomicI64.new(0)
    let read_sum = SharedAtomicI64.new(0)
    let max_conc = SharedAtomicI64.new(0)
    let rounds: i64 = 200

    scope(|s: sink Scope| {
        var r: i64 = 0
        while r < 4 {
            s.spawn(|| {
                var i: i64 = 0
                while i < rounds {
                    rw.with_read(|st: let State| {
                        let cur = active_r.fetch_add(1, ORDER_ACQ_REL()) + 1
                        var prev = max_conc.load(ORDER_RELAXED())
                        while cur > prev {
                            if max_conc.compare_exchange(prev, cur, ORDER_RELAXED()) { break }
                            prev = max_conc.load(ORDER_RELAXED())
                        }
                        if st.val < 100 {
                            let _x = read_sum.fetch_add(-1000000, ORDER_RELAXED())
                        } else {
                            let _x = read_sum.fetch_add(1, ORDER_RELAXED())
                        }
                        let _d = active_r.fetch_add(-1, ORDER_ACQ_REL())
                    })
                    i += 1
                }
            })
            r += 1
        }
        var w: i64 = 0
        while w < 4 {
            s.spawn(|| {
                var i: i64 = 0
                while i < rounds {
                    rw.with_write(|st: inout State| {
                        st.val += 1
                        st.writes += 1
                    })
                    i += 1
                }
            })
            w += 1
        }
    })
    if read_sum.load(ORDER_ACQUIRE()) != 4 * rounds { return 1 }
    let final_st = rw.into_inner()
    if final_st.val != 100 + 4 * rounds or final_st.writes != 4 * rounds { return 2 }

    // 2. Cross-platform Unicode filesystem (UTF-16LE *W on Windows, UTF-8 syscalls on Linux)
    let tmp = fs_temp_dir()
    var base_dir = String.from_bytes(tmp.as_bytes())
    let last_ch = base_dir.as_bytes()[base_dir.len() - 1]
    if last_ch != b'/' and last_ch != b'\\' {
        base_dir.push_byte(b'/')
    }
    base_dir.push_str("pill_dir_π_日本語")
    if fs_exists(base_dir.as_bytes()) {
        let _rm = fs_remove_dir(base_dir.as_bytes())
    }
    match fs_create_dir(base_dir.as_bytes()) {
        Ok(_) => {}
        Err(_) => { return 3 }
    }
    if not fs_is_dir(base_dir.as_bytes()) { return 4 }

    var fpath = String.from_bytes(base_dir.as_bytes())
    fpath.push_str("/pill_日本語_π_🚀.txt")
    let payload = "hello 日本語 π 🚀!"
    match fs_write_file(fpath.as_bytes(), payload) {
        Ok(_) => {}
        Err(_) => { return 5 }
    }
    if not fs_exists(fpath.as_bytes()) or not fs_is_file(fpath.as_bytes()) { return 6 }
    match fs_file_size(fpath.as_bytes()) {
        Ok(sz) => { if sz != u64(payload.len) { return 7 } }
        Err(_) => { return 8 }
    }
    match fs_read_file(fpath.as_bytes()) {
        Ok(bs) => { if not str_eq(bs.as_slice(), payload) { return 9 } }
        Err(_) => { return 10 }
    }
    var found_name = false
    match fs_read_dir(base_dir.as_bytes()) {
        Ok(entries) => {
            var ei: usize = 0
            while ei < entries.len() {
                if str_eq(entries.as_slice()[ei].as_bytes(), "pill_日本語_π_🚀.txt") {
                    found_name = true
                }
                ei += 1
            }
        }
        Err(_) => { return 11 }
    }
    if not found_name { return 12 }

    var rpath = String.from_bytes(base_dir.as_bytes())
    rpath.push_str("/pill_renamed_✓_🔥.txt")
    match fs_rename(fpath.as_bytes(), rpath.as_bytes()) {
        Ok(_) => {}
        Err(_) => { return 13 }
    }
    if fs_exists(fpath.as_bytes()) or not fs_exists(rpath.as_bytes()) { return 14 }
    match fs_remove_file(rpath.as_bytes()) {
        Ok(_) => {}
        Err(_) => { return 15 }
    }
    match fs_remove_dir(base_dir.as_bytes()) {
        Ok(_) => {}
        Err(_) => { return 16 }
    }
    if fs_exists(base_dir.as_bytes()) { return 17 }
    return 0
}
`
	p := filepath.Join(dir, "rwlock_fs.pill")
	if err := os.WriteFile(p, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runWave1Targets(t, pillc, root, p, false)

	expectPillCheckFail(t, pillc, root, dir, "neg_rwlock_nosync", `
import std.sync.mutex { RwLock }
@no_sync struct NoSync { x: i32 }
fn main() -> i32 {
    let _r = RwLock[NoSync].new(NoSync { x: 1 })
    return 0
}
`, "Sync")
}

func TestWave1RegexLinearTimeWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.os { os_monotonic_ns }
import std.core.str { str_eq }
import std.regex { * }
import std.vec { Vec }

fn must_compile(pat: [u8]) -> Regex {
    match Regex.compile(pat) {
        Ok(r) => { return r }
        Err(_) => {
            var empty: [u8] = ""
            match Regex.compile(empty) {
                Ok(r2) => { return r2 }
                Err(_) => { return Regex.compile("a").unwrap_unreachable() }
            }
        }
    }
}

fn check_find(pat: [u8], text: [u8], want_hit: bool, ws: usize, we: usize) -> bool {
    match Regex.compile(pat) {
        Err(_) => { return false }
        Ok(re) => {
            match re.find(text) {
                None => { return not want_hit }
                Some(m) => { return want_hit and m.start == ws and m.end == we }
            }
        }
    }
}

fn check_err_off(pat: [u8], want_off: usize) -> bool {
    match Regex.compile(pat) {
        Ok(_) => { return false }
        Err(e) => { return e.offset == want_off }
    }
}

fn main() -> i32 {
    if not check_find("", "abc", true, 0, 0) { return 1 }
    if not check_find("a.c", "xabcz", true, 1, 4) { return 2 }
    if not check_find("a.c", "a\nc", false, 0, 0) { return 3 }
    if not check_find("^foo$", "foo", true, 0, 3) { return 4 }
    if not check_find("^foo$", "xfoo", false, 0, 0) { return 5 }
    if not check_find("^foo$", "foox", false, 0, 0) { return 6 }
    if not check_find("ab|a", "ab", true, 0, 2) { return 7 }
    if not check_find("a|ab", "ab", true, 0, 1) { return 8 }
    if not check_find("a*", "aaa", true, 0, 3) { return 9 }
    if not check_find("a*?", "aaa", true, 0, 0) { return 10 }
    if not check_find("a+?", "aaa", true, 0, 1) { return 11 }
    if not check_find("a??", "a", true, 0, 0) { return 12 }
    if not check_find("[a-z0-9]+", "--abc42--", true, 2, 7) { return 13 }
    if not check_find("[^0-9]+", "123xyz456", true, 3, 6) { return 14 }
    if not check_find("\\d+\\s+\\w+", "id: 42 foo!", true, 4, 10) { return 15 }
    if not check_find("\\D+", "123ab4", true, 3, 5) { return 16 }
    if not check_find("\\W+", "ab--cd", true, 2, 4) { return 17 }
    if not check_find("\\S+", "  hi  ", true, 2, 4) { return 18 }
    if not check_find("\\n\\r\\t\\\\\\.", "x\n\r\t\\.y", true, 1, 6) { return 19 }
    if not check_find("(ab|cd)+e", "zzcdabe", true, 2, 7) { return 20 }

    match Regex.compile("\\d+") {
        Err(_) => { return 21 }
        Ok(re) => {
            let ms = re.find_all("a1 b22 c333")
            if ms.len() != 3 { return 22 }
            if ms.as_slice()[0].start != 1 or ms.as_slice()[0].end != 2 { return 23 }
            if ms.as_slice()[2].start != 8 or ms.as_slice()[2].end != 11 { return 24 }
            let rep = re.replace_all("a1 b22 c333", "#")
            if not str_eq(rep.as_bytes(), "a# b# c#") { return 25 }
        }
    }
    // Zero-length match termination check
    match Regex.compile("a*") {
        Err(_) => { return 26 }
        Ok(re) => {
            let ms = re.find_all("bb")
            if ms.len() != 3 { return 27 }
            let rep = re.replace_all("b", "X")
            if not str_eq(rep.as_bytes(), "XbX") { return 28 }
        }
    }

    // Syntax errors with exact offsets
    if not check_err_off("(abc", 0) { return 29 }
    if not check_err_off("abc)", 3) { return 30 }
    if not check_err_off("[a-", 0) { return 31 }
    if not check_err_off("[z-a]", 2) { return 32 }
    if not check_err_off("*a", 0) { return 33 }
    if not check_err_off("abc\\", 3) { return 34 }

    // ReDoS linear-time test: (a+)+b against 60 'a's must finish in < 100 ms.
    var redos_in = Vec[u8].with_cap(60)
    var i: usize = 0
    while i < 60 { redos_in.push(b'a'); i += 1 }
    match Regex.compile("(a+)+b") {
        Err(_) => { return 35 }
        Ok(re) => {
            let t0 = os_monotonic_ns()
            let hit = re.is_match(redos_in.as_slice())
            let dt_ms = (os_monotonic_ns() - t0) / 1000000
            if hit { return 36 }
            if dt_ms >= 100 { return 37 }
        }
    }
    return 0
}
`
	// Remove unused must_compile helper containing unwrap_unreachable
	idx := strings.Index(src, "fn must_compile")
	end := strings.Index(src, "fn check_find")
	src = src[:idx] + src[end:]

	p := filepath.Join(dir, "regex_test.pill")
	if err := os.WriteFile(p, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	runWave1Targets(t, pillc, root, p, false)
	if time.Since(start) > 30*time.Second {
		t.Fatalf("regex test took unexpectedly long: %v", time.Since(start))
	}
}

func makeDynamicGzipWithHeaders(payload []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Name = "sample.txt"
	zw.Comment = "header comment"
	zw.Extra = []byte{0x41, 0x42, 0x03, 0x00, 'x', 'y', 'z'}
	zw.ModTime = time.Unix(1700000000, 0)
	_, _ = zw.Write(payload)
	_ = zw.Close()
	return buf.Bytes()
}

func makeGzipWithFhcrc(payload []byte) []byte {
	var raw bytes.Buffer
	zw := gzip.NewWriter(&raw)
	_, _ = zw.Write(payload)
	_ = zw.Close()
	b := raw.Bytes()
	// Insert FHCRC flag (0x02) and header CRC16 after the 10-byte base header.
	out := make([]byte, 0, len(b)+2)
	out = append(out, b[:10]...)
	out[3] |= 0x02
	hc := uint16(crc32.ChecksumIEEE(out[:10]) & 0xFFFF)
	out = append(out, byte(hc&0xFF), byte(hc>>8))
	out = append(out, b[10:]...)
	return out
}

func TestWave1GzipAndSystemInteropWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Build Pill CLI helper tool for bidirectional interop & 200-case fuzz under --check-memory.
	src := `
import std.compress { * }
import std.env { env_args }
import std.fs { fs_read_file, fs_write_file }
import std.vec { Vec }

fn bytes_equal(a: [u8], b: [u8]) -> bool {
    if a.len != b.len { return false }
    var i: usize = 0
    while i < a.len {
        if a[i] != b[i] { return false }
        i += 1
    }
    return true
}

fn check_roundtrip(data: [u8], expect_smaller: bool) -> i32 {
    let dcomp = deflate_compress(data)
    match deflate_decompress(dcomp.as_slice(), data.len + 1024) {
        Ok(back) => {
            if not bytes_equal(back.as_slice(), data) { return 1 }
        }
        Err(_) => { return 2 }
    }
    let gcomp = gzip_compress(data)
    if expect_smaller and gcomp.len() >= data.len { return 3 }
    match gzip_decompress(gcomp.as_slice(), data.len + 1024) {
        Ok(back) => {
            if not bytes_equal(back.as_slice(), data) { return 4 }
        }
        Err(_) => { return 5 }
    }
    return 0
}

fn run_self_tests() -> i32 {
    // 1. Empty, tiny, repetitive, multi-block incompressible (>64KB), >40KB crossing 32KB LZ77 window
    let r0 = check_roundtrip("", false)
    if r0 != 0 { return 10 + r0 }
    let r1 = check_roundtrip("hello", false)
    if r1 != 0 { return 20 + r1 }

    var rep = Vec[u8].with_cap(8192)
    let pat = "The quick brown fox jumps over the lazy dog! 0123456789\n"
    while rep.len() < 8000 {
        var j: usize = 0
        while j < pat.len and rep.len() < 8000 {
            rep.push(pat[j])
            j += 1
        }
    }
    let r2 = check_roundtrip(rep.as_slice(), true)
    if r2 != 0 { return 30 + r2 }

    // 70 KB incompressible xorshift64 stream (exercises stored-block fallback + multi-block)
    var rnd = Vec[u8].with_cap(70000)
    var st: u64 = 0x9E3779B97F4A7C15
    while rnd.len() < 70000 {
        st = st ^ (st << 13)
        st = st ^ (st >> 7)
        st = st ^ (st << 17)
        rnd.push(u8(st & 0xFF))
    }
    let r3 = check_roundtrip(rnd.as_slice(), false)
    if r3 != 0 { return 40 + r3 }

    // 45 KB pattern crossing 32 KB window boundary
    var win = Vec[u8].with_cap(45000)
    var wi: usize = 0
    while wi < 45000 {
        win.push(u8((wi % 251) ^ ((wi / 251) & 15)))
        wi += 1
    }
    let r4 = check_roundtrip(win.as_slice(), false)
    if r4 != 0 { return 50 + r4 }

    // 2. Zip-bomb guard: 100 KB of zeros compressed, decompressed with max_out=1024 must return Err.
    var zeros = Vec[u8].with_cap(100000)
    var zi: usize = 0
    while zi < 100000 { zeros.push(0); zi += 1 }
    let zb = gzip_compress(zeros.as_slice())
    if zb.len() >= 10000 { return 60 }
    match gzip_decompress(zb.as_slice(), 1024) {
        Ok(_) => { return 61 }
        Err(_) => {}
    }

    // 3. 200 corrupted / truncated / invalid cases must all return Err safely.
    let base_gz = gzip_compress(rep.as_slice())
    let bsl = base_gz.as_slice()
    var bad_count: usize = 0
    var c: usize = 0
    while c < 200 {
        var mut_v = Vec[u8].with_cap(bsl.len)
        var k: usize = 0
        while k < bsl.len { mut_v.push(bsl[k]); k += 1 }
        if c < 18 {
            // Truncated to length c
            var tr = Vec[u8].with_cap(c)
            k = 0
            while k < c { tr.push(bsl[k]); k += 1 }
            match gzip_decompress(tr.as_slice(), 65536) {
                Ok(_) => { return 70 }
                Err(_) => { bad_count += 1 }
            }
        } else if c < 100 {
            // Flip checked gzip header bytes (magic/CM/FLG: 0..3) or DEFLATE+trailer bytes (10..len).
            // RFC 1952 MTIME/XFL/OS (bytes 4..9) are unprotected when FHCRC==0.
            var idx: usize = 0
            if c % 11 == 0 {
                idx = c % 4
            } else {
                idx = 10 + ((c * 7) % (bsl.len - 10))
            }
            mut_v.set(idx, bsl[idx] ^ 0xFF)
            match gzip_decompress(mut_v.as_slice(), 65536) {
                Ok(_) => { return 71 }
                Err(_) => { bad_count += 1 }
            }
        } else if c < 160 {
            // Truncate tail by (c - 99) bytes
            let cut = c - 99
            var nlen = bsl.len
            if cut < nlen { nlen = nlen - cut } else { nlen = 0 }
            match gzip_decompress(bsl[0..nlen], 65536) {
                Ok(_) => { return 72 }
                Err(_) => { bad_count += 1 }
            }
        } else if c == 160 {
            // Reserved header flag bit
            mut_v.set(3, 0x80)
            match gzip_decompress(mut_v.as_slice(), 65536) {
                Ok(_) => { return 73 }
                Err(_) => { bad_count += 1 }
            }
        } else if c == 161 {
            // Invalid DEFLATE block type 3
            var b3: [u8; 3] = [0x07, 0x00, 0x00]
            match deflate_decompress(b3[0..3], 1024) {
                Ok(_) => { return 74 }
                Err(_) => { bad_count += 1 }
            }
        } else if c == 162 {
            // Stored block LEN/NLEN mismatch
            var st_bad: [u8; 7] = [0x01, 0x02, 0x00, 0x00, 0x00, 0x41, 0x42]
            match deflate_decompress(st_bad[0..7], 1024) {
                Ok(_) => { return 75 }
                Err(_) => { bad_count += 1 }
            }
        } else {
            // Flip pairs of bytes + append garbage byte
            let idx = (c * 13) % bsl.len
            mut_v.set(idx, bsl[idx] ^ 0x55)
            mut_v.push(0xAA)
            match gzip_decompress(mut_v.as_slice(), 65536) {
                Ok(_) => { return 76 }
                Err(_) => { bad_count += 1 }
            }
        }
        c += 1
    }
    if bad_count != 200 { return 79 }
    return 0
}

fn main() -> i32 {
    let args = env_args()
    if args.len() == 1 {
        return run_self_tests()
    }
    if args.len() == 4 {
        let mode = args.as_slice()[1].as_bytes()
        let in_p = args.as_slice()[2].as_bytes()
        let out_p = args.as_slice()[3].as_bytes()
        let data = match fs_read_file(in_p) {
            Ok(v) => v,
            Err(_) => { return 90 },
        }
        if bytes_equal(mode, "c") {
            let gz = gzip_compress(data.as_slice())
            match fs_write_file(out_p, gz.as_slice()) {
                Ok(_) => { return 0 }
                Err(_) => { return 91 }
            }
        } else if bytes_equal(mode, "d") {
            match gzip_decompress(data.as_slice(), 16777216) {
                Ok(raw) => {
                    match fs_write_file(out_p, raw.as_slice()) {
                        Ok(_) => { return 0 }
                        Err(_) => { return 92 }
                    }
                }
                Err(_) => { return 93 }
            }
        } else if bytes_equal(mode, "dfail") {
            match gzip_decompress(data.as_slice(), 16777216) {
                Ok(_) => { return 94 }
                Err(_) => { return 0 }
            }
        }
    }
    return 99
}
`
	srcPath := filepath.Join(dir, "compress_tool.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runWave1Targets(t, pillc, root, srcPath, false)

	// Bidirectional interop with Go compress/gzip (headers FEXTRA/FNAME/FCOMMENT, FHCRC, concat) + /usr/bin/gzip.
	winChk := filepath.Join(dir, "compress_tool_chk.exe")
	payload := bytes.Repeat([]byte("Pill RFC 1951/1952 DEFLATE & gzip interoperability test line!\n"), 200)
	rawPath := filepath.Join(dir, "in.bin")
	pillGz := filepath.Join(dir, "pill.gz")
	goHdrGz := filepath.Join(dir, "go_hdr.gz")
	goFhcrcGz := filepath.Join(dir, "go_fhcrc.gz")
	goBadFhcrcGz := filepath.Join(dir, "go_bad_fhcrc.gz")
	goConcatGz := filepath.Join(dir, "go_concat.gz")
	outBin := filepath.Join(dir, "out.bin")
	if err := os.WriteFile(rawPath, payload, 0644); err != nil {
		t.Fatal(err)
	}
	// Pill compresses -> Go decompresses
	if out, err := exec.Command(winChk, "c", rawPath, pillGz).CombinedOutput(); err != nil {
		t.Fatalf("pill compress failed: %v\n%s", err, out)
	}
	gzBytes, err := os.ReadFile(pillGz)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		t.Fatalf("Go gzip.NewReader rejected Pill output: %v", err)
	}
	var got bytes.Buffer
	if _, err := got.ReadFrom(zr); err != nil {
		t.Fatalf("Go gzip read failed: %v", err)
	}
	if err := zr.Close(); err != nil {
		t.Fatalf("Go gzip close failed: %v", err)
	}
	if !bytes.Equal(got.Bytes(), payload) {
		t.Fatalf("Go decompressed mismatch: got %d bytes, want %d bytes", got.Len(), len(payload))
	}

	// Go dynamic Huffman + FEXTRA/FNAME/FCOMMENT -> Pill decompresses
	hdrData := makeDynamicGzipWithHeaders(payload)
	if err := os.WriteFile(goHdrGz, hdrData, 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(winChk, "d", goHdrGz, outBin).CombinedOutput(); err != nil {
		t.Fatalf("pill decompress dynamic+headers failed: %v\n%s", err, out)
	}
	if gotB, _ := os.ReadFile(outBin); !bytes.Equal(gotB, payload) {
		t.Fatalf("dynamic+headers roundtrip mismatch")
	}

	// FHCRC valid + invalid
	fhData := makeGzipWithFhcrc(payload)
	if err := os.WriteFile(goFhcrcGz, fhData, 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(winChk, "d", goFhcrcGz, outBin).CombinedOutput(); err != nil {
		t.Fatalf("pill decompress FHCRC failed: %v\n%s", err, out)
	}
	if gotB, _ := os.ReadFile(outBin); !bytes.Equal(gotB, payload) {
		t.Fatalf("FHCRC roundtrip mismatch")
	}
	badFh := append([]byte(nil), fhData...)
	badFh[10] ^= 0xFF
	if err := os.WriteFile(goBadFhcrcGz, badFh, 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(winChk, "dfail", goBadFhcrcGz, outBin).CombinedOutput(); err != nil {
		t.Fatalf("pill should have rejected corrupted FHCRC: %v\n%s", err, out)
	}

	// Concatenated 2-member gzip stream
	var concat bytes.Buffer
	concat.Write(gzBytes)
	concat.Write(hdrData)
	if err := os.WriteFile(goConcatGz, concat.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(winChk, "d", goConcatGz, outBin).CombinedOutput(); err != nil {
		t.Fatalf("pill decompress concat failed: %v\n%s", err, out)
	}
	wantConcat := append(append([]byte(nil), payload...), payload...)
	if gotB, _ := os.ReadFile(outBin); !bytes.Equal(gotB, wantConcat) {
		t.Fatalf("concat roundtrip mismatch")
	}

	// Real /usr/bin/gzip interop via WSL (when available).
	if wslAvailable() {
		toWsl := func(p string) string {
			abs, _ := filepath.Abs(p)
			vol := strings.ToLower(string(abs[0]))
			rest := strings.ReplaceAll(abs[2:], "\\", "/")
			return "/mnt/" + vol + rest
		}
		// Pill -> /usr/bin/gzip -dc
		if out, err := exec.Command("wsl", "bash", "-c", "gzip -dc '"+toWsl(pillGz)+"' > '"+toWsl(outBin)+"'").CombinedOutput(); err != nil {
			t.Fatalf("/usr/bin/gzip -dc rejected Pill gzip: %v\n%s", err, out)
		}
		if gotB, _ := os.ReadFile(outBin); !bytes.Equal(gotB, payload) {
			t.Fatalf("/usr/bin/gzip -dc mismatch")
		}
		// /usr/bin/gzip -1 and -9 -> Pill decompresses
		for _, lvl := range []string{"-1", "-9"} {
			sysGz := filepath.Join(dir, "sys_"+strings.TrimPrefix(lvl, "-")+".gz")
			if out, err := exec.Command("wsl", "bash", "-c", "gzip "+lvl+" -c '"+toWsl(rawPath)+"' > '"+toWsl(sysGz)+"'").CombinedOutput(); err != nil {
				t.Fatalf("/usr/bin/gzip %s failed: %v\n%s", lvl, err, out)
			}
			if out, err := exec.Command(winChk, "d", sysGz, outBin).CombinedOutput(); err != nil {
				t.Fatalf("pill decompress /usr/bin/gzip %s failed: %v\n%s", lvl, err, out)
			}
			if gotB, _ := os.ReadFile(outBin); !bytes.Equal(gotB, payload) {
				t.Fatalf("/usr/bin/gzip %s roundtrip mismatch", lvl)
			}
		}
	} else {
		t.Log("WSL unavailable; skipping /usr/bin/gzip interop")
	}
}
