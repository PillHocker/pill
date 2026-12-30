package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStage4NetPollerUdpDnsIpv6WinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.os { * }
import std.core.str { str_eq }
import std.net.dns { * }
import std.net.dns_wire { * }
import std.net.poller { * }
import std.net.tcp { * }
import std.net.udp { * }
import std.sync.atomic { * }
import std.sync.mutex { SharedAtomicI64 }
import std.thread { * }

fn mock_dns_server(fd: i64, stop: SharedAtomicI64) {
    var buf: [u8; 512] = [0; 512]
    var from_ip: u32 = 0
    var from_port: u16 = 0
    let _to = udp_set_read_timeout_ms(fd, 100)
    var handled: i32 = 0
    while stop.load(ORDER_ACQUIRE()) == 0 and handled < 2 {
        let n = unsafe { udp_recv_from_ipv4(fd, (&buf[0]) as *mut u8, 512, inout from_ip, inout from_port) }
        if n < 12 { continue }
        // Parse QTYPE after QNAME starting at byte 12
        var pos: usize = 12
        while pos < usize(n) and buf[pos] != 0 {
            pos = pos + 1 + usize(buf[pos])
        }
        if pos + 5 > usize(n) { continue }
        let qend = pos + 5
        let qtype = (u32(buf[pos + 1]) << 8) | u32(buf[pos + 2])
        var resp: [u8; 512] = [0; 512]
        var k: usize = 0
        while k < qend {
            resp[k] = buf[k]
            k += 1
        }
        resp[2] = 0x81 // QR=1, RD=1
        resp[3] = 0x80 // RA=1, RCODE=0
        resp[6] = 0
        resp[7] = 1    // ANCOUNT=1
        var out = qend
        // Pointer compression to QNAME at offset 12 (0xC00C)
        resp[out] = 0xC0
        resp[out + 1] = 0x0C
        out += 2
        if qtype == 28 {
            // AAAA ::1
            resp[out] = 0; resp[out + 1] = 28
            resp[out + 2] = 0; resp[out + 3] = 1
            resp[out + 4] = 0; resp[out + 5] = 0; resp[out + 6] = 0; resp[out + 7] = 60
            resp[out + 8] = 0; resp[out + 9] = 16
            out += 10
            var zi: usize = 0
            while zi < 15 { resp[out + zi] = 0; zi += 1 }
            resp[out + 15] = 1
            out += 16
        } else {
            // A 127.0.0.42
            resp[out] = 0; resp[out + 1] = 1
            resp[out + 2] = 0; resp[out + 3] = 1
            resp[out + 4] = 0; resp[out + 5] = 0; resp[out + 6] = 0; resp[out + 7] = 60
            resp[out + 8] = 0; resp[out + 9] = 4
            out += 10
            resp[out] = 127; resp[out + 1] = 0; resp[out + 2] = 0; resp[out + 3] = 42
            out += 4
        }
        let _s = udp_send_to_ipv4(fd, from_ip, from_port, resp[0..out])
        handled += 1
    }
}

fn main() -> i32 {
    // 1. IOCP (Windows) / epoll (Linux) async poller: read, write, and cross-thread wake
    var pport: u16 = 0
    let plfd = tcp_listen_ipv4_ephemeral(net_ipv4(127, 0, 0, 1), 8, inout pport)
    if plfd < 0 or pport == 0 { return 1 }
    let cfd = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), pport, 2000)
    if cfd < 0 { let _ = tcp_close_fd(plfd); return 2 }
    let sfd = tcp_accept_timeout_ms(plfd, 2000)
    if sfd < 0 { let _ = tcp_close_fd(cfd); let _ = tcp_close_fd(plfd); return 3 }

    let poller = Poller.new()
    if not poller.is_valid() { return 4 }
    if not poller.register_fd(cfd, 101) { return 5 }
    if not poller.register_fd(sfd, 102) { return 6 }
    let msg = "hello-poller"
    var rbuf: [u8; 64] = [0; 64]
    if not poller.submit_read(sfd, 102, unsafe { (&rbuf[0]) as *mut u8 }, 64) { return 7 }
    if not poller.submit_write(cfd, 101, msg.ptr, msg.len) { return 8 }
    var got_w = false
    var got_r = false
    var rlen: usize = 0
    var tries: i32 = 0
    while (not got_w or not got_r) and tries < 10 {
        var ev = NetEvent { kind: 0, err: 0, token: 0, bytes: 0 }
        if not poller.wait_one(2000, inout ev) { return 9 }
        if ev.kind == POLL_WRITE() and ev.token == 101 and ev.bytes == 12 { got_w = true }
        else if ev.kind == POLL_READ() and ev.token == 102 and ev.bytes > 0 {
            got_r = true
            rlen = usize(ev.bytes)
        }
        tries += 1
    }
    if not got_w or not got_r or not str_eq(rbuf[0..rlen], "hello-poller") { return 10 }

    // Cross-thread poller wake()
    var wake_ok = false
    scope(|s: sink Scope| {
        s.spawn(|| {
            os_sleep_ms(20)
            poller.wake()
        })
        var wev = NetEvent { kind: 0, err: 0, token: 0, bytes: 0 }
        if poller.wait_one(2000, inout wev) and wev.kind == POLL_WAKE() {
            wake_ok = true
        }
    })
    if not wake_ok { return 11 }
    poller.unregister_fd(cfd)
    poller.unregister_fd(sfd)

    // 2. TCP read timeout against idle loopback peer
    let _rt = tcp_set_read_timeout_ms(cfd, 60)
    var tbuf: [u8; 16] = [0; 16]
    let t0 = os_monotonic_ns()
    let tn = unsafe { tcp_read_fd(cfd, (&tbuf[0]) as *mut u8, 16) }
    let t_ms = (os_monotonic_ns() - t0) / 1000000
    if tn > 0 or t_ms > 1500 { return 12 }
    let _ = tcp_close_fd(cfd)
    let _ = tcp_close_fd(sfd)
    let _ = tcp_close_fd(plfd)

    // 3. IPv6 TCP loopback (::1:0)
    var p6: u16 = 0
    let l6 = tcp_listen_ipv6(net_ipv6_loopback(), 0, 8, inout p6)
    if l6 < 0 or p6 == 0 { return 13 }
    let c6 = tcp_connect_ipv6_timeout(net_ipv6_loopback(), p6, 2000)
    if c6 < 0 { let _ = tcp_close_fd(l6); return 14 }
    let s6 = tcp_accept_timeout_ms(l6, 2000)
    if s6 < 0 { return 15 }
    let v6m = "v6ok"
    let _w6 = unsafe { tcp_write_all_fd(c6, v6m.ptr, v6m.len) }
    var b6: [u8; 16] = [0; 16]
    let n6 = unsafe { tcp_read_fd(s6, (&b6[0]) as *mut u8, 16) }
    let _ = tcp_close_fd(c6)
    let _ = tcp_close_fd(s6)
    let _ = tcp_close_fd(l6)
    if n6 != 4 or not str_eq(b6[0..4], "v6ok") { return 16 }

    // 4. UDP IPv4 + IPv6 + read timeout
    var up4a: u16 = 0
    var up4b: u16 = 0
    let u4a = udp_bind_ipv4(net_ipv4(127, 0, 0, 1), 0, inout up4a)
    let u4b = udp_bind_ipv4(net_ipv4(127, 0, 0, 1), 0, inout up4b)
    if u4a < 0 or u4b < 0 { return 17 }
    let _ut = udp_set_read_timeout_ms(u4b, 50)
    let _us4 = udp_send_to_ipv4(u4a, net_ipv4(127, 0, 0, 1), up4b, "udp4")
    var ub: [u8; 32] = [0; 32]
    var sip: u32 = 0
    var sport: u16 = 0
    let un4 = unsafe { udp_recv_from_ipv4(u4b, (&ub[0]) as *mut u8, 32, inout sip, inout sport) }
    if un4 != 4 or not str_eq(ub[0..4], "udp4") or sport != up4a { return 18 }
    let utmo = unsafe { udp_recv_from_ipv4(u4b, (&ub[0]) as *mut u8, 32, inout sip, inout sport) }
    if utmo >= 0 { return 19 }
    let _ = udp_close(u4a)
    let _ = udp_close(u4b)

    var up6a: u16 = 0
    var up6b: u16 = 0
    let u6a = udp_bind_ipv6(net_ipv6_loopback(), 0, inout up6a)
    let u6b = udp_bind_ipv6(net_ipv6_loopback(), 0, inout up6b)
    if u6a < 0 or u6b < 0 { return 20 }
    let _ut6 = udp_set_read_timeout_ms(u6b, 100)
    let _us6 = udp_send_to_ipv6(u6a, net_ipv6_loopback(), up6b, "udp6")
    var sa6: [u8; 16] = [0; 16]
    var sp6: u16 = 0
    let un6 = unsafe { udp_recv_from_ipv6(u6b, (&ub[0]) as *mut u8, 32, inout sa6, inout sp6) }
    let _ = udp_close(u6a)
    let _ = udp_close(u6b)
    if un6 != 4 or not str_eq(ub[0..4], "udp6") or sp6 != up6a { return 21 }

    // 5. DNS literals + localhost + loopback RFC 1035 UDP responder (A + AAAA)
    let d4 = dns_lookup("127.0.0.1")
    if not d4.ok or d4.is_v6 or d4.ipv4_be != net_ipv4(127, 0, 0, 1) { return 22 }
    let d6 = dns_lookup("::1")
    if not d6.ok or not d6.is_v6 or d6.ipv6[15] != 1 { return 23 }
    let dl = dns_lookup("localhost")
    if not dl.ok { return 24 }

    var dns_port: u16 = 0
    let dns_fd = udp_bind_ipv4(net_ipv4(127, 0, 0, 1), 0, inout dns_port)
    if dns_fd < 0 { return 25 }
    let dns_stop = SharedAtomicI64.new(0)
    var qa_ok = false
    var qaaaa_ok = false
    scope(|s: sink Scope| {
        s.spawn(|| {
            mock_dns_server(dns_fd, dns_stop)
        })
        os_sleep_ms(10)
        let ra = dns_query_udp_ipv4(net_ipv4(127, 0, 0, 1), dns_port, "test.pill.local", false, 1000)
        qa_ok = ra.ok and not ra.is_v6 and ra.ipv4_be == net_ipv4(127, 0, 0, 42)
        let raaaa = dns_query_udp_ipv4(net_ipv4(127, 0, 0, 1), dns_port, "v6.pill.local", true, 1000)
        qaaaa_ok = raaaa.ok and raaaa.is_v6 and raaaa.ipv6[15] == 1
        dns_stop.store(1, ORDER_RELEASE())
    })
    let _ = udp_close(dns_fd)
    if not qa_ok { return 26 }
    if not qaaaa_ok { return 27 }
    return 0
}
`
	srcPath := filepath.Join(dir, "net_all.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// Windows MIR
	winExe := filepath.Join(dir, "net_all.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, string(out))
	}

	// Windows --check-memory
	winChk := filepath.Join(dir, "net_all_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", winChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win check-memory run failed: %v\n%s", err, string(out))
	}

	// Linux ELF64 (WSL)
	if _, err := exec.LookPath("wsl"); err == nil {
		linBin := filepath.Join(dir, "net_all_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exited %d (out: %s)", rc, out)
		}
	} else {
		t.Log("WSL unavailable; skipping Linux net/poller checks")
	}
}

func TestStage4HttpServerAndClientWinAndLinux(t *testing.T) {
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
import std.sync.atomic { * }
import std.sync.mutex { SharedAtomicI64 }
import std.thread { * }

fn raw_send_recv_status(port: u16, req: [u8], expect_prefix: [u8]) -> bool {
    let fd = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), port, 2000)
    if fd < 0 { return false }
    let _rt = tcp_set_read_timeout_ms(fd, 1000)
    let _w = unsafe { tcp_write_all_fd(fd, req.ptr, req.len) }
    var buf: [u8; 512] = [0; 512]
    let n = unsafe { tcp_read_fd(fd, (&buf[0]) as *mut u8, 512) }
    let _c = tcp_close_fd(fd)
    if n < i64(expect_prefix.len) { return false }
    return str_eq(buf[0..expect_prefix.len], expect_prefix)
}

fn main() -> i32 {
    let cfg = HttpServerConfig {
        max_header_bytes: 512,
        max_body_bytes: 256,
        max_headers: 16,
        read_timeout_ms: 200,
        write_timeout_ms: 1000,
        keepalive_timeout_ms: 1500,
        max_requests_per_conn: 100,
        workers: 4,
    }
    let srv = HttpServer.bind_loopback(0, cfg)
    if not srv.is_valid() { return 1 }
    let port = srv.port()
    var fail_code: i32 = 0

    scope(|s: sink Scope| {
        s.spawn(|| {
            srv.serve(|req: let HttpRequestOwned| -> HttpResponseOwned {
                let p = req.path.as_bytes()
                if str_eq(p, "/chunked") {
                    return HttpResponseOwned.new_chunked(200, "OK", "text/plain", req.body.as_slice())
                }
                if str_eq(p, "/echo") {
                    return HttpResponseOwned.new(200, "OK", "text/plain", req.body.as_slice())
                }
                return HttpResponseOwned.new(200, "OK", "text/plain", "ok")
            })
        })
        os_sleep_ms(20)

        // 1. Keep-alive: 3 requests over ONE single TCP connection
        match HttpClientConn.connect_ipv4(net_ipv4(127, 0, 0, 1), port, 2000) {
            Some(conn0) => {
                var c = conn0
                match c.request("GET", "/", "127.0.0.1", "", "", true, false) {
                    Some(r) => { if r.status != 200 or not str_eq(r.body.as_slice(), "ok") { fail_code = 2 } }
                    None => { fail_code = 3 }
                }
                if fail_code == 0 {
                    match c.request("POST", "/echo", "127.0.0.1", "text/plain", "keepalive-body", true, false) {
                        Some(r) => { if r.status != 200 or not str_eq(r.body.as_slice(), "keepalive-body") { fail_code = 4 } }
                        None => { fail_code = 5 }
                    }
                }
                if fail_code == 0 {
                    match c.request("POST", "/chunked", "127.0.0.1", "text/plain", "chunk-roundtrip-payload-1234567890", false, true) {
                        Some(r) => {
                            if r.status != 200 or not r.chunked or not str_eq(r.body.as_slice(), "chunk-roundtrip-payload-1234567890") {
                                fail_code = 6
                            }
                        }
                        None => { fail_code = 7 }
                    }
                }
                c.close()
            }
            None => { fail_code = 8 }
        }
        if fail_code == 0 {
            if srv.connections_served() != 1 or srv.requests_served() != 3 {
                fail_code = 9
            }
        }

        // 2. Oversized header -> 431
        if fail_code == 0 {
            var big_hdr: [u8; 700] = [b'a'; 700]
            big_hdr[0] = b'G'; big_hdr[1] = b'E'; big_hdr[2] = b'T'; big_hdr[3] = b' '
            big_hdr[4] = b'/'; big_hdr[5] = b' '; big_hdr[6] = b'H'; big_hdr[7] = b'T'
            big_hdr[8] = b'T'; big_hdr[9] = b'P'; big_hdr[10] = b'/'; big_hdr[11] = b'1'
            big_hdr[12] = b'.'; big_hdr[13] = b'1'; big_hdr[14] = b'\r'; big_hdr[15] = b'\n'
            big_hdr[16] = b'X'; big_hdr[17] = b'-'; big_hdr[18] = b'A'; big_hdr[19] = b':'
            big_hdr[696] = b'\r'; big_hdr[697] = b'\n'; big_hdr[698] = b'\r'; big_hdr[699] = b'\n'
            if not raw_send_recv_status(port, big_hdr[0..700], "HTTP/1.1 431") {
                fail_code = 10
            }
        }

        // 3. Oversized body -> 413
        if fail_code == 0 {
            if not raw_send_recv_status(port, "POST /echo HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 400\r\n\r\n", "HTTP/1.1 413") {
                fail_code = 11
            }
        }

        // 4. Malformed request line -> 400
        if fail_code == 0 {
            if not raw_send_recv_status(port, "GARBAGE\r\n\r\n", "HTTP/1.1 400") {
                fail_code = 12
            }
        }

        // 5. Slow-client timeout protection (~200 ms) while server stays healthy
        if fail_code == 0 {
            let slow_fd = tcp_connect_ipv4_timeout(net_ipv4(127, 0, 0, 1), port, 2000)
            if slow_fd < 0 {
                fail_code = 13
            } else {
                let partial = "GET / HTTP/1.1\r\n"
                let _sw = unsafe { tcp_write_all_fd(slow_fd, partial.ptr, partial.len) }
                let _srt = tcp_set_read_timeout_ms(slow_fd, 1500)
                var sbuf: [u8; 64] = [0; 64]
                let st0 = os_monotonic_ns()
                let sn = unsafe { tcp_read_fd(slow_fd, (&sbuf[0]) as *mut u8, 64) }
                let elapsed = (os_monotonic_ns() - st0) / 1000000
                let _sc = tcp_close_fd(slow_fd)
                if sn > 0 or elapsed > 1200 {
                    fail_code = 14
                }
            }
        }

        // 6. 4 concurrent clients x 5 keep-alive requests = 20 requests
        if fail_code == 0 {
            let ok_cnt = SharedAtomicI64.new(0)
            scope(|cs: sink Scope| {
                var ti: i32 = 0
                while ti < 4 {
                    cs.spawn(|| {
                        match HttpClientConn.connect_ipv4(net_ipv4(127, 0, 0, 1), port, 2000) {
                            Some(cc0) => {
                                var cc = cc0
                                var ri: i32 = 0
                                while ri < 5 {
                                    match cc.request("GET", "/", "127.0.0.1", "", "", ri < 4, false) {
                                        Some(r) => {
                                            if r.status == 200 {
                                                let _o = ok_cnt.fetch_add(1, ORDER_RELAXED())
                                            }
                                        }
                                        None => { break }
                                    }
                                    ri += 1
                                }
                                cc.close()
                            }
                            None => {}
                        }
                    })
                    ti += 1
                }
            })
            if ok_cnt.load(ORDER_ACQUIRE()) != 20 {
                fail_code = 15
            }
        }

        srv.request_shutdown()
    })
    return fail_code
}
`
	srcPath := filepath.Join(dir, "http_all.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// Windows MIR
	winExe := filepath.Join(dir, "http_all.exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, string(out))
	}

	// Windows --check-memory
	winChk := filepath.Join(dir, "http_all_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", winChk)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win check-memory run failed: %v\n%s", err, string(out))
	}

	// Linux ELF64 (WSL)
	if _, err := exec.LookPath("wsl"); err == nil {
		linBin := filepath.Join(dir, "http_all_lin")
		cmd = exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, string(out))
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exited %d (out: %s)", rc, out)
		}
	} else {
		t.Log("WSL unavailable; skipping Linux HTTP server/client checks")
	}
}
