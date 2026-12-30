package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage3SystemAndJsonWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	childSrc := `
import std.env { * }

fn main() -> i32 {
    let args = env_args()
    if args.len() < 3 { return 1 }
    if args.as_slice()[1].as_bytes() != "alpha beta" { return 2 }
    if args.as_slice()[2].as_bytes() != "42" { return 3 }
    match env_var("PILL_TEST_ENV") {
        Some(v) => { if v.as_bytes() != "hello_world" { return 4 } },
        None => { return 5 },
    }
    return 37
}
`
	childPath := filepath.Join(dir, "child.pill")
	if err := os.WriteFile(childPath, []byte(childSrc), 0644); err != nil {
		t.Fatal(err)
	}

	mainSrc := `
import std.env { * }
import std.flag { * }
import std.fs { * }
import std.io { * }
import std.json { * }
import std.log { * }
import std.path { * }
import std.process { * }
import std.random { * }
import std.string { String }
import std.time { * }

fn check_path() -> i32 {
    if not path_is_abs("/usr/bin") or not path_is_abs("C:\\tmp\\a") or path_is_abs("rel/a") { return 1 }
    if path_join("a/b/", "c").as_bytes() != "a/b/c" { return 2 }
    if path_join("a/b", "/abs").as_bytes() != "/abs" { return 3 }
    if path_dirname("/a/b/c.txt") != "/a/b" { return 4 }
    if path_basename("/a/b/c.txt") != "c.txt" { return 5 }
    if path_ext("/a/b/c.txt") != ".txt" { return 6 }
    if path_ext("/a/.gitignore") != "" { return 7 }
    if path_normalize("a/./b/../c//d").as_bytes() != "a/c/d" { return 8 }
    if path_normalize("/a/b/../../c").as_bytes() != "/c" { return 9 }
    return 0
}

fn check_time_random() -> i32 {
    if UtcDateTime.from_unix_secs(0, 0).format_iso8601().as_bytes() != "1970-01-01T00:00:00Z" { return 1 }
    if UtcDateTime.from_unix_secs(951782400, 0).format_iso8601().as_bytes() != "2000-02-29T00:00:00Z" { return 2 }
    if UtcDateTime.from_unix_secs(1798502400, 0).format_iso8601().as_bytes() != "2026-12-29T00:00:00Z" { return 3 }
    let t0 = Instant.now()
    sleep(Duration.from_millis(2))
    let dt = t0.elapsed()
    if dt.nanos == 0 and t0.duration_since(t0).nanos != 0 { return 4 }
    let now = UtcDateTime.now()
    if now.year < 2024 { return 5 }

    var r1 = Rng.from_seed(12345)
    var r2 = Rng.from_seed(12345)
    if r1.next_u64() != r2.next_u64() { return 6 }
    let f = r1.next_f64()
    if f < 0.0 or f >= 1.0 { return 7 }
    var k: i32 = 0
    while k < 20 {
        let v = r1.next_range(-5, 5)
        if v < -5 or v >= 5 { return 8 }
        k += 1
    }
    let s1 = secure_u64()
    let s2 = secure_u64()
    if s1 == 0 and s2 == 0 { return 9 }
    return 0
}

fn check_flag_log_io() -> i32 {
    var fs = FlagSet.new()
    fs.add_i64("port", b'p', "Port number", 80)
    fs.add_bool("verbose", b'v', "Verbose mode", false)
    fs.add_str("host", b'H', "Host name", "127.0.0.1")
    var argv: [[u8]; 5] = ["--port=8080", "-v", "-H", "localhost", "input.json"]
    match fs.parse(argv[0..5]) {
        Ok(help) => { if help { return 1 } },
        Err(_e) => { return 2 },
    }
    if fs.get_i64("port") != 8080 or not fs.get_bool("verbose") or fs.get_str("host") != "localhost" { return 3 }
    if fs.positional_count() != 1 or fs.positional(0) != "input.json" { return 4 }
    let ht = fs.help_text("app")
    if ht.len() < 20 { return 5 }

    var harg: [[u8]; 1] = ["--help"]
    match fs.parse(harg[0..1]) {
        Ok(help) => { if not help { return 6 } },
        Err(_e) => { return 6 },
    }
    var bad: [[u8]; 1] = ["--nope"]
    match fs.parse(bad[0..1]) {
        Ok(_x) => { return 7 },
        Err(_e) => {},
    }

    let lg = Logger { min_level: LOG_WARN(), include_time: false }
    var ks: [[u8]; 1] = ["k"]
    var vs: [[u8]; 1] = ["a b"]
    let rec = lg.format_record(LOG_WARN(), "hello", ks[0..1], vs[0..1])
    if rec.as_bytes() != "level=WARN msg=hello k=\"a b\"" { return 8 }

    var sr = SliceReader.from_slice("one\r\ntwo\nthree")
    match sr.read_line() { Some(l) => { if l != "one" { return 9 } }, None => { return 9 } }
    match sr.read_line() { Some(l) => { if l != "two" { return 10 } }, None => { return 10 } }
    match sr.read_line() { Some(l) => { if l != "three" { return 11 } }, None => { return 11 } }
    match sr.read_line() { Some(_l) => { return 12 }, None => {} }

    var bw = BufWriter.to_stderr(8)
    if bw.buffered_len() != 0 { return 13 }
    return 0
}

fn check_json() -> i32 {
    let raw = "{\"s\":\"a\\nb\\t\\uD83D\\uDE00\",\"i\":-9223372036854775808,\"f\":1.5e2,\"arr\":[true,false,null]}"
    match json_parse(raw) {
        Ok(doc) => {
            let root = doc.root()
            match doc.object_get(root, "s") {
                Some(id) => {
                    match doc.as_str(id) {
                        Some(sv) => {
                            let want: [u8; 8] = [b'a', b'\n', b'b', b'\t', 0xF0, 0x9F, 0x98, 0x80]
                            if sv != want[0..8] { return 1 }
                        },
                        None => { return 1 },
                    }
                },
                None => { return 1 },
            }
            match doc.object_get(root, "i") {
                Some(id) => {
                    match doc.as_i64(id) {
                        Some(iv) => { if iv != -9223372036854775807 - 1 { return 2 } },
                        None => { return 2 },
                    }
                },
                None => { return 2 },
            }
            match doc.object_get(root, "f") {
                Some(id) => {
                    match doc.as_f64(id) {
                        Some(fv) => { if fv != 150.0 { return 3 } },
                        None => { return 3 },
                    }
                },
                None => { return 3 },
            }
            match doc.object_get(root, "arr") {
                Some(aid) => {
                    if doc.array_len(aid) != 3 { return 4 }
                    match doc.array_get(aid, 0) {
                        Some(e0) => {
                            match doc.as_bool(e0) { Some(b) => { if not b { return 5 } }, None => { return 5 } }
                        },
                        None => { return 5 },
                    }
                },
                None => { return 4 },
            }
            let rt = json_stringify(doc)
            match json_parse(rt.as_bytes()) {
                Ok(_d2) => {},
                Err(_e2) => { return 6 },
            }
            let pr = json_stringify_pretty(doc, 2)
            if pr.len() <= rt.len() { return 7 }
        },
        Err(_e) => { return 8 },
    }

    // Reject strict RFC 8259 violations & check multiline line/col reporting
    var bads: [[u8]; 7] = [
        "01",
        "[1,2,]",
        "{\"a\":1,}",
        "{\"a\" 1}",
        "\"raw\nctrl\"",
        "\"\\uD800\"",
        "123 true",
    ]
    var bi: usize = 0
    while bi < 7 {
        match json_parse(bads[bi]) {
            Ok(_x) => { return 10 + i32(bi) },
            Err(_e) => {},
        }
        bi += 1
    }
    match json_parse("{\n  \"a\": 01\n}") {
        Ok(_x) => { return 20 },
        Err(e) => { if e.line != 2 or e.col != 9 { return 21 } },
    }
    var deep = String.with_cap(270)
    var di: usize = 0
    while di < 130 { deep.push_byte(b'['); di += 1 }
    di = 0
    while di < 130 { deep.push_byte(b']'); di += 1 }
    match json_parse(deep.as_bytes()) {
        Ok(_x) => { return 22 },
        Err(_e) => {},
    }
    return 0
}

fn check_fs_env_process(work_dir: [u8], child_exe: [u8]) -> i32 {
    let sub = path_join(work_dir, "sub")
    match fs_create_dir(sub.as_bytes()) { Ok(_x) => {}, Err(_e) => { return 1 } }
    if not fs_exists(sub.as_bytes()) or not fs_is_dir(sub.as_bytes()) { return 2 }

    let f1 = path_join(sub.as_bytes(), "hello.txt")
    match fs_write_file(f1.as_bytes(), "pill stage3") { Ok(_x) => {}, Err(_e) => { return 3 } }
    if not fs_is_file(f1.as_bytes()) { return 4 }
    match fs_file_size(f1.as_bytes()) {
        Ok(sz) => { if sz != 11 { return 5 } },
        Err(_e) => { return 5 },
    }
    match fs_read_file(f1.as_bytes()) {
        Ok(bs) => { if bs.as_slice() != "pill stage3" { return 6 } },
        Err(_e) => { return 6 },
    }

    let f2 = path_join(sub.as_bytes(), "renamed.txt")
    match fs_rename(f1.as_bytes(), f2.as_bytes()) { Ok(_x) => {}, Err(_e) => { return 7 } }
    if fs_exists(f1.as_bytes()) or not fs_exists(f2.as_bytes()) { return 8 }

    match fs_read_dir(sub.as_bytes()) {
        Ok(ents) => {
            if ents.len() != 1 or ents.as_slice()[0].as_bytes() != "renamed.txt" { return 9 }
        },
        Err(_e) => { return 9 },
    }
    match fs_remove_file(f2.as_bytes()) { Ok(_x) => {}, Err(_e) => { return 10 } }
    match fs_remove_dir(sub.as_bytes()) { Ok(_x) => {}, Err(_e) => { return 11 } }
    if fs_exists(sub.as_bytes()) { return 12 }

    let td = fs_temp_dir()
    if td.is_empty() { return 13 }

    match env_current_dir() {
        Ok(cw) => { if cw.is_empty() { return 14 } },
        Err(_e) => { return 14 },
    }
    match env_var("PILL_TEST_ENV") {
        Some(v) => { if v.as_bytes() != "hello_world" { return 15 } },
        None => { return 15 },
    }
    match env_var("PILL_TEST_MISSING_9999") {
        Some(_v) => { return 16 },
        None => {},
    }

    var cargs: [[u8]; 2] = ["alpha beta", "42"]
    match process_run(child_exe, cargs[0..2]) {
        Ok(code) => { if code != 37 { return 17 } },
        Err(_e) => { return 18 },
    }
    match process_run(path_join(work_dir, "no_such_bin_xyz").as_bytes(), cargs[0..0]) {
        Ok(_c) => { return 19 },
        Err(_e) => {},
    }
    return 0
}

fn main() -> i32 {
    let args = env_args()
    if args.len() < 3 { return 1 }

    let r1 = check_path(); if r1 != 0 { return 10 + r1 }
    let r2 = check_time_random(); if r2 != 0 { return 30 + r2 }
    let r3 = check_flag_log_io(); if r3 != 0 { return 50 + r3 }
    let r4 = check_json(); if r4 != 0 { return 70 + r4 }
    let r5 = check_fs_env_process(args.as_slice()[1].as_bytes(), args.as_slice()[2].as_bytes())
    if r5 != 0 { return 100 + r5 }
    return 0
}
`
	mainPath := filepath.Join(dir, "main.pill")
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0644); err != nil {
		t.Fatal(err)
	}

	build := func(src, out string, extra ...string) {
		a := append([]string{"build"}, extra...)
		a = append(a, src, "-o", out)
		cmd := exec.Command(pillc, a...)
		cmd.Dir = root
		if res, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %v failed: %v\n%s", a, err, string(res))
		}
	}

	// 1. Windows MIR & --check-memory
	winChild := filepath.Join(dir, "child.exe")
	winMain := filepath.Join(dir, "main.exe")
	winChk := filepath.Join(dir, "main_chk.exe")
	winWork := filepath.Join(dir, "work_win")
	if err := os.MkdirAll(winWork, 0755); err != nil {
		t.Fatal(err)
	}
	build(childPath, winChild)
	build(mainPath, winMain)
	build(mainPath, winChk, "--check-memory")

	for _, exe := range []string{winMain, winChk} {
		cmd := exec.Command(exe, winWork, winChild)
		cmd.Env = append(os.Environ(), "PILL_TEST_ENV=hello_world")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s failed: %v\n%s", filepath.Base(exe), err, string(out))
		}
	}

	if _, err := exec.LookPath("wsl"); err != nil {
		t.Log("WSL unavailable; skipping Linux runs")
		return
	}

	// 2. Linux ELF64 & --check-memory
	linChild := filepath.Join(dir, "child_lin")
	linMain := filepath.Join(dir, "main_lin")
	linChk := filepath.Join(dir, "main_chk_lin")
	build(childPath, linChild, "--target=linux")
	build(mainPath, linMain, "--target=linux")
	build(mainPath, linChk, "--target=linux", "--check-memory")

	toWsl := func(p string) string {
		abs, err := filepath.Abs(p)
		if err != nil {
			t.Fatal(err)
		}
		return "/mnt/" + strings.ToLower(abs[:1]) + filepath.ToSlash(abs[2:])
	}

	for _, pair := range []struct{ name, bin string }{
		{"linux", linMain},
		{"linux_check_mem", linChk},
	} {
		script := fmt.Sprintf(
			"d=$(mktemp -d)\ncp %q \"$d/child\"\ncp %q \"$d/main\"\nchmod +x \"$d/child\" \"$d/main\"\nset +e\nPILL_TEST_ENV=hello_world \"$d/main\" \"$d\" \"$d/child\"\nrc=$?\nrm -rf \"$d\"\necho RC=$rc\n",
			toWsl(linChild), toWsl(pair.bin),
		)
		cmd := exec.Command("wsl", "bash", "-s")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s wsl run failed: %v\n%s", pair.name, err, string(out))
		}
		if !strings.Contains(string(out), "RC=0") {
			t.Fatalf("%s failed: %q", pair.name, string(out))
		}
	}
}
