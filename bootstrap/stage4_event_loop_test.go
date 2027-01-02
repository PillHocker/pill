package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStage4EventLoopHttpServerWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.os { * }
import std.core.str { str_eq }
import std.http.client { * }
import std.http.http { * }
import std.http.server { * }
import std.net.tcp { * }
import std.thread { * }

fn send_raw_and_read(port: u16, req: [u8], timeout_ms: u64, out_buf: *mut u8, out_cap: usize) -> i64 {
    let fd = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), port, timeout_ms)
    if fd < 0 { return -1 }
    let _rt = tcp_set_read_timeout_ms(fd, timeout_ms)
    let _wt = tcp_set_write_timeout_ms(fd, timeout_ms)
    if req.len > 0 {
        let w = unsafe { tcp_write_all_fd(fd, req.ptr, req.len) }
        if w < 0 {
            let _c = tcp_close_fd(fd)
            return -2
        }
    }
    var total: usize = 0
    while total < out_cap {
        let n = unsafe { tcp_read_fd(fd, ((out_buf as usize) + total) as *mut u8, out_cap - total) }
        if n <= 0 { break }
        total += usize(n)
    }
    let _c = tcp_close_fd(fd)
    return i64(total)
}

fn contains_bytes(hay: [u8], needle: [u8]) -> bool {
    if needle.len == 0 { return true }
    if needle.len > hay.len { return false }
    var i: usize = 0
    while i + needle.len <= hay.len {
        var ok = true
        var j: usize = 0
        while j < needle.len {
            if hay[i + j] != needle[j] { ok = false; break }
            j += 1
        }
        if ok { return true }
        i += 1
    }
    return false
}

fn handle_req(req: let HttpRequestOwned) -> HttpResponseOwned {
    let p = req.path.as_bytes()
    if str_eq(p, "/hello") {
        return HttpResponseOwned.new(200, "OK", "text/plain", "hello-ev")
    }
    if str_eq(p, "/echo") {
        return HttpResponseOwned.new_chunked(200, "OK", "text/plain", req.body.as_slice())
    }
    return HttpResponseOwned.new(404, "Not Found", "text/plain", "missing")
}

fn main() -> i32 {
    let cfg = HttpServerConfig {
        max_header_bytes: 2048,
        max_body_bytes: 4096,
        max_headers: 16,
        read_timeout_ms: 400,
        write_timeout_ms: 2000,
        keepalive_timeout_ms: 5000,
        max_requests_per_conn: 100,
        workers: 2,
    }
    let srv = HttpServer.bind_loopback(0, cfg)
    if not srv.is_valid() { return 1 }
    let port = srv.port()

    let srv_v6 = HttpServer.bind_loopback_v6(0, cfg)
    let has_v6 = srv_v6.is_valid()
    var v6_port: u16 = 0
    if has_v6 { v6_port = srv_v6.port() }

    var fail: i32 = 0
    scope(|s: sink Scope| {
        s.spawn(|| {
            srv.serve_event_loop(handle_req)
        })
        if has_v6 {
            s.spawn(|| {
                srv_v6.serve_event_loop(handle_req)
            })
        }
        os_sleep_ms(30)

        // 1. Keep-alive reuse (10 sequential requests on one connection)
        match HttpClientConn.connect_ipv4(net_ipv4(127, 0, 0, 1), port, 2000) {
            Some(cli) => {
                var c = cli
                var ki: i64 = 0
                while ki < 10 and fail == 0 {
                    match c.request("GET", "/hello", "127.0.0.1", "", "", ki < 9, false) {
                        Some(r) => {
                            if r.status != 200 or not str_eq(r.body.as_slice(), "hello-ev") {
                                fail = 2
                            }
                        }
                        None => { fail = 3 }
                    }
                    ki += 1
                }
                c.close()
            }
            None => { fail = 4 }
        }

        // 2. Chunked request and chunked response
        if fail == 0 {
            match HttpClientConn.connect_ipv4(net_ipv4(127, 0, 0, 1), port, 2000) {
                Some(cli2) => {
                    var c2 = cli2
                    match c2.request("POST", "/echo", "127.0.0.1", "text/plain", "chunk-ev-payload-12345", false, true) {
                        Some(r2) => {
                            if r2.status != 200 or not r2.chunked or not str_eq(r2.body.as_slice(), "chunk-ev-payload-12345") {
                                fail = 5
                            }
                        }
                        None => { fail = 6 }
                    }
                    c2.close()
                }
                None => { fail = 7 }
            }
        }

        // 3. Pipelined requests (2 requests in one write)
        if fail == 0 {
            var rbuf: [u8; 4096] = [0; 4096]
            let pipe_req = "GET /hello HTTP/1.1\r\nHost: x\r\n\r\nGET /hello HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"
            let rn = send_raw_and_read(port, pipe_req, 2000, unsafe { (&rbuf[0]) as *mut u8 }, 4096)
            if rn <= 0 {
                fail = 8
            } else {
                let rs = rbuf[0..usize(rn)]
                var hits: i64 = 0
                var pos: usize = 0
                let pat = "hello-ev"
                while pos + pat.len <= rs.len {
                    if contains_bytes(rs[pos..(pos + pat.len)], pat) {
                        hits += 1
                        pos += pat.len
                    } else {
                        pos += 1
                    }
                }
                if hits != 2 { fail = 9 }
            }
        }

        // 4. Split-byte slow-drip request across multiple writes
        if fail == 0 {
            let sfd = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), port, 2000)
            if sfd < 0 {
                fail = 10
            } else {
                let _rt = tcp_set_read_timeout_ms(sfd, 2000)
                let p1 = "GET /hel"
                let p2 = "lo HTTP/1.1\r\nHo"
                let p3 = "st: a\r\nConnection: close\r\n\r\n"
                let _w1 = unsafe { tcp_write_all_fd(sfd, p1.ptr, p1.len) }
                os_sleep_ms(20)
                let _w2 = unsafe { tcp_write_all_fd(sfd, p2.ptr, p2.len) }
                os_sleep_ms(20)
                let _w3 = unsafe { tcp_write_all_fd(sfd, p3.ptr, p3.len) }
                var sbuf: [u8; 1024] = [0; 1024]
                var stot: usize = 0
                while stot < 1024 {
                    let n = unsafe { tcp_read_fd(sfd, ((&sbuf[0]) as usize + stot) as *mut u8, 1024 - stot) }
                    if n <= 0 { break }
                    stot += usize(n)
                }
                let _sc = tcp_close_fd(sfd)
                if not contains_bytes(sbuf[0..stot], "200 OK") or not contains_bytes(sbuf[0..stot], "hello-ev") {
                    fail = 11
                }
            }
        }

        // 5. Smuggling / malformed / limit rejections (400 CL+TE, 400 dup CL, 400 space-before-colon, 400 NUL, 413, 431)
        if fail == 0 {
            var mbuf: [u8; 1024] = [0; 1024]
            let cl_te = "POST /echo HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\nabcd"
            let n1 = send_raw_and_read(port, cl_te, 2000, unsafe { (&mbuf[0]) as *mut u8 }, 1024)
            if n1 <= 0 or not contains_bytes(mbuf[0..usize(n1)], "400 Bad Request") { fail = 12 }

            let dup_cl = "POST /echo HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\nContent-Length: 4\r\n\r\nabcd"
            let n2 = send_raw_and_read(port, dup_cl, 2000, unsafe { (&mbuf[0]) as *mut u8 }, 1024)
            if fail == 0 and (n2 <= 0 or not contains_bytes(mbuf[0..usize(n2)], "400 Bad Request")) { fail = 13 }

            let sp_hdr = "GET /hello HTTP/1.1\r\nHost : x\r\n\r\n"
            let n3 = send_raw_and_read(port, sp_hdr, 2000, unsafe { (&mbuf[0]) as *mut u8 }, 1024)
            if fail == 0 and (n3 <= 0 or not contains_bytes(mbuf[0..usize(n3)], "400 Bad Request")) { fail = 14 }

            var nul_req: [u8; 33] = [0; 33]
            let base_n = "GET /helXlo HTTP/1.1\r\nHost: x\r\n\r\n"
            var ni: usize = 0
            while ni < 33 { nul_req[ni] = base_n[ni]; ni += 1 }
            nul_req[8] = 0
            let n4 = send_raw_and_read(port, nul_req[0..33], 2000, unsafe { (&mbuf[0]) as *mut u8 }, 1024)
            if fail == 0 and (n4 <= 0 or not contains_bytes(mbuf[0..usize(n4)], "400 Bad Request")) { fail = 15 }

            let big_body = "POST /echo HTTP/1.1\r\nHost: x\r\nContent-Length: 5000\r\n\r\n"
            let n5 = send_raw_and_read(port, big_body, 2000, unsafe { (&mbuf[0]) as *mut u8 }, 1024)
            if fail == 0 and (n5 <= 0 or not contains_bytes(mbuf[0..usize(n5)], "413 Payload Too Large")) { fail = 16 }

            var big_hdr: [u8; 2200] = [b'a'; 2200]
            let bh_pre = "GET /hello HTTP/1.1\r\nX-Big: "
            var bi: usize = 0
            while bi < bh_pre.len { big_hdr[bi] = bh_pre[bi]; bi += 1 }
            big_hdr[2196] = b'\r'
            big_hdr[2197] = b'\n'
            big_hdr[2198] = b'\r'
            big_hdr[2199] = b'\n'
            let n6 = send_raw_and_read(port, big_hdr[0..2200], 2000, unsafe { (&mbuf[0]) as *mut u8 }, 1024)
            if fail == 0 and (n6 <= 0 or not contains_bytes(mbuf[0..usize(n6)], "431")) { fail = 17 }
        }

        // 6. Slow-client timeout enforcement (partial header dropped after read_timeout_ms=400)
        if fail == 0 {
            let sl_fd = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), port, 2000)
            if sl_fd < 0 {
                fail = 18
            } else {
                let partial = "GET /hello HTTP/1.1\r\nHost: slow"
                let _sw = unsafe { tcp_write_all_fd(sl_fd, partial.ptr, partial.len) }
                let _srt = tcp_set_read_timeout_ms(sl_fd, 1500)
                var sink_b: [u8; 64] = [0; 64]
                let got = unsafe { tcp_read_fd(sl_fd, (&sink_b[0]) as *mut u8, 64) }
                let _scl = tcp_close_fd(sl_fd)
                if got > 0 { fail = 19 }
            }
        }

        // 7. 64 simultaneous open idle keep-alive connections served by only 2 event-loop workers
        if fail == 0 {
            var fds: [i64; 64] = [-1; 64]
            var fi: usize = 0
            while fi < 64 {
                fds[fi] = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), port, 2000)
                if fds[fi] < 0 { fail = 20; break }
                let _rt = tcp_set_read_timeout_ms(fds[fi], 2000)
                let req1 = "GET /hello HTTP/1.1\r\nHost: x\r\nConnection: keep-alive\r\n\r\n"
                let _w = unsafe { tcp_write_all_fd(fds[fi], req1.ptr, req1.len) }
                var tbuf: [u8; 512] = [0; 512]
                let n = unsafe { tcp_read_fd(fds[fi], (&tbuf[0]) as *mut u8, 512) }
                if n <= 0 or not contains_bytes(tbuf[0..usize(n)], "hello-ev") { fail = 21; break }
                fi += 1
            }
            if fail == 0 {
                // While all 64 remain idle and open, send one more request on connection 0 and 63.
                var idx_pair: [usize; 2] = [0, 63]
                var pi: usize = 0
                while pi < 2 {
                    let cfd = fds[idx_pair[pi]]
                    let req2 = "GET /hello HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"
                    let _w = unsafe { tcp_write_all_fd(cfd, req2.ptr, req2.len) }
                    var tbuf2: [u8; 512] = [0; 512]
                    let n2 = unsafe { tcp_read_fd(cfd, (&tbuf2[0]) as *mut u8, 512) }
                    if n2 <= 0 or not contains_bytes(tbuf2[0..usize(n2)], "hello-ev") { fail = 22; break }
                    pi += 1
                }
            }
            fi = 0
            while fi < 64 {
                if fds[fi] >= 0 { let _c = tcp_close_fd(fds[fi]) }
                fi += 1
            }
        }

        // 8. IPv6 loopback check (when supported)
        if fail == 0 and has_v6 {
            let fd6 = tcp_connect_ipv6_timeout(net_ipv6_loopback(), v6_port, 2000)
            if fd6 < 0 {
                fail = 23
            } else {
                let _rt6 = tcp_set_read_timeout_ms(fd6, 2000)
                let req6 = "GET /hello HTTP/1.1\r\nHost: [::1]\r\nConnection: close\r\n\r\n"
                let _w6 = unsafe { tcp_write_all_fd(fd6, req6.ptr, req6.len) }
                var b6: [u8; 512] = [0; 512]
                let n6r = unsafe { tcp_read_fd(fd6, (&b6[0]) as *mut u8, 512) }
                let _c6 = tcp_close_fd(fd6)
                if n6r <= 0 or not contains_bytes(b6[0..usize(n6r)], "hello-ev") { fail = 24 }
            }
        }

        srv.request_shutdown()
        if has_v6 { srv_v6.request_shutdown() }
    })

    if fail != 0 { return fail }
    if srv.active_connections() != 0 { return 25 }
    // 10 keep-alive + 1 chunked + 2 pipelined + 1 slow-drip + 64 + 2 idle reuse = 80 valid requests
    if srv.requests_served() != 80 { return 26 }
    return 0
}
`
	srcPath := filepath.Join(dir, "ev_http.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// Windows MIR (IOCP)
	winExe := filepath.Join(dir, "ev_http.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, string(out))
	}

	// Windows --check-memory (IOCP)
	winChk := filepath.Join(dir, "ev_http_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", winChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win check-memory run failed: %v\n%s", err, string(out))
	}

	// Linux ELF64 (epoll)
	if wslAvailable() {
		linBin := filepath.Join(dir, "ev_http_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exited %d (out: %s)", rc, out)
		}
	} else {
		t.Log("WSL unavailable; skipping Linux epoll event-loop test")
	}
}
