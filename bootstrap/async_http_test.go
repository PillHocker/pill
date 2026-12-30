package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStdlibAsyncHttpAndNet(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `import std.core.io { * }
import std.core.fmt { * }
import std.core.str { * }
import std.http.http { * }
import std.async.runtime { * }
import std.net.tcp { * }

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

fn main() -> i32 {
    unsafe {
        // 1. HTTP/1.1 request parsing & response formatting
        let raw = "POST /api/v1/items HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\n\r\nhello"
        let req = http_parse_request(raw)
        if not req.ok { return 1 }
        if not str_eq(req.method, "POST") { return 2 }
        if not str_eq(req.path, "/api/v1/items") { return 3 }
        if not str_eq(req.version, "HTTP/1.1") { return 4 }
        if not str_eq(req.body, "hello") { return 5 }

        let heap = GetProcessHeap()
        let buf = HeapAlloc(heap, 8, 512)
        var fb = fmt_from_raw(buf, 512)
        http_format_response(inout fb, 200, "OK", "text/plain", "world")
        let resp = fmt_slice(fb)
        if not str_starts_with(resp, "HTTP/1.1 200 OK\r\n") { return 6 }
        if not str_ends_with(resp, "\r\n\r\nworld") { return 7 }
        HeapFree(heap, 0, buf)

        // 2. Structured AsyncScope task scheduling & deterministic cancellation
        let tbuf = HeapAlloc(heap, 8, 256) as *mut AsyncTask
        var sc = async_scope_from_raw(tbuf, 8)
        let t0 = async_spawn(inout sc, 10)
        let t1 = async_spawn(inout sc, 20)
        let t2 = async_spawn(inout sc, 30)
        if t0 != 0 or t1 != 1 or t2 != 2 { return 8 }
        let next0 = async_next_pending(sc)
        if next0 != 0 { return 9 }
        async_complete(inout sc, 0, 100)
        if async_next_pending(sc) != 1 { return 10 }
        async_cancel(inout sc)
        if async_next_pending(sc) != -1 { return 11 }
        if sc.tasks[1].state != 2 or sc.tasks[2].state != 2 { return 12 }
        HeapFree(heap, 0, tbuf as *mut u8)

        // 3. Net byte-order & IPv4 helpers
        if net_htons(8080) != 0x901F { return 13 }
        if net_ipv4(127, 0, 0, 1) != 0x0100007F { return 14 }
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "async_http.pill")
	exePath := filepath.Join(dir, "async_http.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "build", srcPath, "-o", exePath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build async_http failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("run async_http failed: %v\n%s", err, string(out))
	}
}
