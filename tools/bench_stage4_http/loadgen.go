// tools/bench_stage4_http/loadgen.go — Stage 4 benchmark, idle-RSS audit & malformed-HTTP fuzzer.
// Strictly targets 127.0.0.1 loopback only; kills all spawned child servers cleanly on exit.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type runningSrv struct {
	cmd  *exec.Cmd
	port int
	pid  int
}

func startServer(binPath string, args ...string) (*runningSrv, error) {
	cmd := exec.Command(binPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	lineCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			lineCh <- strings.TrimSpace(sc.Text())
		} else {
			lineCh <- ""
		}
		_, _ = io.Copy(io.Discard, stdout)
	}()
	select {
	case line := <-lineCh:
		if !strings.HasPrefix(line, "PORT=") {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, fmt.Errorf("expected PORT=, got %q", line)
		}
		port, err := strconv.Atoi(strings.TrimPrefix(line, "PORT="))
		if err != nil || port <= 0 {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, fmt.Errorf("invalid port line %q", line)
		}
		time.Sleep(50 * time.Millisecond)
		return &runningSrv{cmd: cmd, port: port, pid: cmd.Process.Pid}, nil
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("server startup timeout")
	}
}

func (s *runningSrv) stop() {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return
	}
	if conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", s.port), 300*time.Millisecond); err == nil {
		_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
		_, _ = conn.Write([]byte("POST /__shutdown HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\nContent-Length: 0\r\n\r\n"))
		_, _ = io.Copy(io.Discard, conn)
		_ = conn.Close()
	}
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = s.cmd.Process.Kill()
		<-done
	}
}

func readVmRSSKB(pid int) int64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				v, err := strconv.ParseInt(fields[1], 10, 64)
				if err == nil {
					return v
				}
			}
		}
	}
	return -1
}

type benchRes struct {
	rps        float64
	p50        time.Duration
	p95        time.Duration
	p99        time.Duration
	errs       int64
	reqs       int64
	sampleErrs []string
}

func readHTTPResp(br *bufio.Reader) (int, error) {
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return 0, err
	}
	parts := strings.SplitN(strings.TrimSpace(statusLine), " ", 3)
	if len(parts) < 2 {
		return 0, fmt.Errorf("bad status line: %q", statusLine)
	}
	code, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, err
	}
	contentLen := 0
	for {
		h, err := br.ReadString('\n')
		if err != nil {
			return 0, err
		}
		h = strings.TrimRight(h, "\r\n")
		if h == "" {
			break
		}
		if idx := strings.IndexByte(h, ':'); idx > 0 {
			name := strings.ToLower(strings.TrimSpace(h[:idx]))
			if name == "content-length" {
				v, err := strconv.Atoi(strings.TrimSpace(h[idx+1:]))
				if err == nil {
					contentLen = v
				}
			}
		}
	}
	if contentLen > 0 {
		if _, err := io.CopyN(io.Discard, br, int64(contentLen)); err != nil {
			return 0, err
		}
	}
	return code, nil
}

func runWorkload(port, conns int, dur time.Duration, mode string) benchRes {
	getHealth := []byte("GET /health HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: keep-alive\r\n\r\n")
	postKV := []byte("POST /kv HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Type: application/json\r\nContent-Length: 23\r\nConnection: keep-alive\r\n\r\n{\"key\":\"hits\",\"val\":42}")
	getKV := []byte("GET /kv/hits HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: keep-alive\r\n\r\n")

	var wg sync.WaitGroup
	var totalReqs, totalErrs atomic.Int64
	var errMu sync.Mutex
	errSet := make(map[string]struct{})
	sampleErrs := make([]string, 0, 5)
	recordErr := func(msg string) {
		totalErrs.Add(1)
		errMu.Lock()
		if len(sampleErrs) < 5 {
			if _, ok := errSet[msg]; !ok {
				errSet[msg] = struct{}{}
				sampleErrs = append(sampleErrs, msg)
			}
		}
		errMu.Unlock()
	}
	latLists := make([][]time.Duration, conns)
	warmupEnd := time.Now().Add(250 * time.Millisecond)
	benchEnd := warmupEnd.Add(dur)
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	for ci := 0; ci < conns; ci++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp4", addr, 2*time.Second)
			if err != nil {
				recordErr(fmt.Sprintf("dial: %v", err))
				return
			}
			defer conn.Close()
			if tc, ok := conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			br := bufio.NewReaderSize(conn, 4096)
			lats := make([]time.Duration, 0, 8192)
			var step int64
			for {
				now := time.Now()
				if !now.Before(benchEnd) {
					break
				}
				var req []byte
				if mode == "json" {
					if step%2 == 0 {
						req = postKV
					} else {
						req = getKV
					}
				} else {
					req = getHealth
				}
				step++
				t0 := time.Now()
				_ = conn.SetDeadline(t0.Add(2 * time.Second))
				if _, err := conn.Write(req); err != nil {
					recordErr(fmt.Sprintf("write: %v", err))
					return
				}
				code, err := readHTTPResp(br)
				if err != nil {
					recordErr(fmt.Sprintf("read: %v", err))
					return
				}
				if code != 200 {
					recordErr(fmt.Sprintf("status: %d", code))
					return
				}
				dt := time.Since(t0)
				if !t0.Before(warmupEnd) {
					totalReqs.Add(1)
					if len(lats) < 200000 {
						lats = append(lats, dt)
					}
				}
			}
			latLists[id] = lats
		}(ci)
	}
	wg.Wait()

	all := make([]time.Duration, 0, totalReqs.Load())
	for _, ls := range latLists {
		all = append(all, ls...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	res := benchRes{
		reqs:       totalReqs.Load(),
		errs:       totalErrs.Load(),
		rps:        float64(totalReqs.Load()) / dur.Seconds(),
		sampleErrs: sampleErrs,
	}
	if len(all) > 0 {
		res.p50 = all[len(all)*50/100]
		res.p95 = all[len(all)*95/100]
		res.p99 = all[len(all)*99/100]
	}
	return res
}

func measureIdleRSS(binPath string, label string, args []string, counts []int) error {
	srv, err := startServer(binPath, args...)
	if err != nil {
		return err
	}
	defer srv.stop()
	addr := fmt.Sprintf("127.0.0.1:%d", srv.port)
	getHealth := []byte("GET /health HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: keep-alive\r\n\r\n")
	rss0 := readVmRSSKB(srv.pid)
	fmt.Printf("IDLE_RSS %-18s conns=%5d rss_kb=%d\n", label, 0, rss0)

	conns := make([]net.Conn, 0, counts[len(counts)-1])
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for _, target := range counts {
		for len(conns) < target {
			c, err := net.DialTimeout("tcp4", addr, 2*time.Second)
			if err != nil {
				return fmt.Errorf("%s dial %d failed: %w", label, len(conns), err)
			}
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := c.Write(getHealth); err != nil {
				_ = c.Close()
				return fmt.Errorf("%s write %d failed: %w", label, len(conns), err)
			}
			br := bufio.NewReader(c)
			code, err := readHTTPResp(br)
			if err != nil || code != 200 {
				_ = c.Close()
				return fmt.Errorf("%s health %d failed: code=%d err=%v", label, len(conns), code, err)
			}
			conns = append(conns, c)
		}
		time.Sleep(150 * time.Millisecond)
		rss := readVmRSSKB(srv.pid)
		deltaPer := float64(rss-rss0) / float64(target)
		fmt.Printf("IDLE_RSS %-18s conns=%5d rss_kb=%d delta_kb=%d kb_per_conn=%.2f\n", label, target, rss, rss-rss0, deltaPer)
	}
	// Verify first and last idle connections still respond cleanly.
	for _, idx := range []int{0, len(conns) - 1} {
		c := conns[idx]
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := c.Write(getHealth); err != nil {
			return fmt.Errorf("%s post-idle write[%d]: %w", label, idx, err)
		}
		code, err := readHTTPResp(bufio.NewReader(c))
		if err != nil || code != 200 {
			return fmt.Errorf("%s post-idle resp[%d]: code=%d err=%v", label, idx, code, err)
		}
	}
	return nil
}

func runMalformedFuzz(binPath string, cases int) error {
	srv, err := startServer(binPath, "--mode=eventloop", "--workers=2")
	if err != nil {
		return err
	}
	defer srv.stop()
	addr := fmt.Sprintf("127.0.0.1:%d", srv.port)
	rng := rand.New(rand.NewSource(42))

	fixed := [][]byte{
		[]byte(""),
		[]byte("GARBAGE\r\n\r\n"),
		[]byte("GET / HTTP/2.0\r\nHost: x\r\n\r\n"),
		[]byte("GET /hel\x00lo HTTP/1.1\r\nHost: x\r\n\r\n"),
		[]byte("GET /a\rb HTTP/1.1\r\nHost: x\r\n\r\n"),
		[]byte("GET / HTTP/1.1\nHost: x\n\n"),
		[]byte("GET / HTTP/1.1\r\nHost : x\r\n\r\n"),
		[]byte("POST /kv HTTP/1.1\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\nabcd"),
		[]byte("POST /kv HTTP/1.1\r\nContent-Length: 4\r\nContent-Length: 4\r\n\r\nabcd"),
		[]byte("POST /kv HTTP/1.1\r\nContent-Length: -1\r\n\r\n"),
		[]byte("POST /kv HTTP/1.1\r\nContent-Length: 99999999999999999999\r\n\r\n"),
		[]byte("POST /kv HTTP/1.1\r\nContent-Length: 1000000\r\n\r\n"),
		[]byte("POST /echo HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\nZZZ\r\n\r\n"),
		[]byte("POST /echo HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nabc\r\n0\r\n\r\n"),
		[]byte("GET /health HTTP/1.1\r\nHost: x\r\n"),
		bytes.Repeat([]byte("A"), 32768),
		append([]byte("GET /health HTTP/1.1\r\nX-A: "), append(bytes.Repeat([]byte("b"), 20000), []byte("\r\n\r\n")...)...),
		[]byte("POST /kv HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\n{bad}"),
		[]byte("GET /health HTTP/1.1\r\nHost: x\r\n\r\nGARBAGE\r\n\r\n"),
	}

	rssStart := readVmRSSKB(srv.pid)
	var fwg sync.WaitGroup
	var firstErr atomic.Value
	const workers = 8
	for w := 0; w < workers; w++ {
		fwg.Add(1)
		go func(wid int) {
			defer fwg.Done()
			wrng := rand.New(rand.NewSource(int64(42 + wid*1009)))
			for i := wid; i < cases; i += workers {
				var payload []byte
				if i < len(fixed) {
					payload = fixed[i]
				} else {
					n := wrng.Intn(512)
					payload = make([]byte, n)
					switch i % 6 {
					case 0:
						wrng.Read(payload)
					case 1:
						p := []byte("POST /kv HTTP/1.1\r\nHost: x\r\nContent-Length: ")
						p = append(p, strconv.Itoa(wrng.Intn(100000))...)
						p = append(p, "\r\n\r\n"...)
						p = append(p, bytes.Repeat([]byte{'{'}, wrng.Intn(64))...)
						payload = p
					case 2:
						p := []byte("POST /echo HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n")
						p = append(p, fmt.Sprintf("%x\r\n", wrng.Intn(300))...)
						p = append(p, bytes.Repeat([]byte{'x'}, wrng.Intn(40))...)
						payload = p
					case 3:
						p := []byte("GET /")
						for j := 0; j < wrng.Intn(80); j++ {
							p = append(p, byte(wrng.Intn(256)))
						}
						p = append(p, " HTTP/1.1\r\nHost: x\r\n\r\n"...)
						payload = p
					case 4:
						p := []byte("GET /health HTTP/1.1\r\n")
						for j := 0; j < wrng.Intn(80); j++ {
							p = append(p, fmt.Sprintf("H%d: v%d\r\n", j, j)...)
						}
						p = append(p, "\r\n"...)
						payload = p
					case 5:
						wrng.Read(payload)
						if len(payload) > 4 {
							copy(payload[len(payload)-4:], "\r\n\r\n")
						}
					}
				}
				conn, err := net.DialTimeout("tcp4", addr, 1*time.Second)
				if err != nil {
					firstErr.CompareAndSwap("", fmt.Sprintf("fuzz case %d dial failed (server dead?): %v", i, err))
					return
				}
				if tc, ok := conn.(*net.TCPConn); ok && i%7 == 0 {
					_ = tc.SetLinger(0) // abrupt RST
				}
				_ = conn.SetDeadline(time.Now().Add(5 * time.Millisecond))
				_, _ = conn.Write(payload)
				if i%3 != 0 {
					buf := make([]byte, 512)
					_, _ = conn.Read(buf)
				}
				_ = conn.Close()
			}
		}(w)
	}
	fwg.Wait()
	_ = rng
	if msg, ok := firstErr.Load().(string); ok && msg != "" {
		return fmt.Errorf("%s", msg)
	}

	// Verify server still handles valid JSON POST + GET after all malformed attacks.
	conn, err := net.DialTimeout("tcp4", addr, 2*time.Second)
	if err != nil {
		return fmt.Errorf("post-fuzz dial failed: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Write([]byte("POST /kv HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Type: application/json\r\nContent-Length: 23\r\nConnection: keep-alive\r\n\r\n{\"key\":\"fuzz\",\"val\":99}"))
	br := bufio.NewReader(conn)
	code1, err := readHTTPResp(br)
	if err != nil || code1 != 200 {
		return fmt.Errorf("post-fuzz POST /kv failed: code=%d err=%v", code1, err)
	}
	_, _ = conn.Write([]byte("GET /kv/fuzz HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n"))
	code2, err := readHTTPResp(br)
	if err != nil || code2 != 200 {
		return fmt.Errorf("post-fuzz GET /kv/fuzz failed: code=%d err=%v", code2, err)
	}
	time.Sleep(150 * time.Millisecond)
	rssEnd := readVmRSSKB(srv.pid)
	fmt.Printf("FUZZ cases=%d status=OK rss_start_kb=%d rss_end_kb=%d delta_kb=%d\n", cases, rssStart, rssEnd, rssEnd-rssStart)
	return nil
}

func main() {
	pillBin := flag.String("pill", "", "path to compiled pill_service")
	goBin := flag.String("go", "", "path to compiled go_service")
	fuzzCases := flag.Int("fuzz", 5000, "malformed HTTP fuzz cases")
	idleMax := flag.Int("idle-max", 4000, "max idle keep-alive connections")
	flag.Parse()
	if *pillBin == "" || *goBin == "" {
		fmt.Fprintln(os.Stderr, "usage: loadgen -pill <bin> -go <bin>")
		os.Exit(2)
	}

	pi, err := os.Stat(*pillBin)
	if err != nil {
		panic(err)
	}
	gi, err := os.Stat(*goBin)
	if err != nil {
		panic(err)
	}
	fmt.Printf("SIZE pill_bytes=%d go_bytes=%d ratio=%.2fx\n", pi.Size(), gi.Size(), float64(gi.Size())/float64(pi.Size()))

	targets := []struct {
		name string
		bin  string
		mode string
	}{
		{"pill_eventloop", *pillBin, "eventloop"},
		{"pill_threads", *pillBin, "threads"},
		{"go_net_http", *goBin, "eventloop"},
	}

	dur := 2 * time.Second
	for _, workers := range []int{1, 4} {
		for _, tgt := range targets {
			srv, err := startServer(tgt.bin, fmt.Sprintf("--mode=%s", tgt.mode), fmt.Sprintf("--workers=%d", workers))
			if err != nil {
				fmt.Fprintf(os.Stderr, "start %s w=%d failed: %v\n", tgt.name, workers, err)
				os.Exit(1)
			}
			c := 4
			if tgt.mode == "threads" && workers < 4 {
				c = workers
			}
			r4h := runWorkload(srv.port, c, dur, "health")
			r4j := runWorkload(srv.port, c, dur, "json")
			fmt.Printf("BENCH %-14s w=%d c=%2d %-6s rps=%9.0f p50=%v p95=%v p99=%v errs=%d\n", tgt.name, workers, c, "health", r4h.rps, r4h.p50.Round(time.Microsecond), r4h.p95.Round(time.Microsecond), r4h.p99.Round(time.Microsecond), r4h.errs)
			if len(r4h.sampleErrs) > 0 {
				fmt.Printf("  ERRS: %s\n", strings.Join(r4h.sampleErrs, " | "))
			}
			fmt.Printf("BENCH %-14s w=%d c=%2d %-6s rps=%9.0f p50=%v p95=%v p99=%v errs=%d\n", tgt.name, workers, c, "json", r4j.rps, r4j.p50.Round(time.Microsecond), r4j.p95.Round(time.Microsecond), r4j.p99.Round(time.Microsecond), r4j.errs)
			if len(r4j.sampleErrs) > 0 {
				fmt.Printf("  ERRS: %s\n", strings.Join(r4j.sampleErrs, " | "))
			}
			if tgt.mode != "threads" {
				r32h := runWorkload(srv.port, 32, dur, "health")
				r32j := runWorkload(srv.port, 32, dur, "json")
				fmt.Printf("BENCH %-14s w=%d c=%2d %-6s rps=%9.0f p50=%v p95=%v p99=%v errs=%d\n", tgt.name, workers, 32, "health", r32h.rps, r32h.p50.Round(time.Microsecond), r32h.p95.Round(time.Microsecond), r32h.p99.Round(time.Microsecond), r32h.errs)
				if len(r32h.sampleErrs) > 0 {
					fmt.Printf("  ERRS: %s\n", strings.Join(r32h.sampleErrs, " | "))
				}
				fmt.Printf("BENCH %-14s w=%d c=%2d %-6s rps=%9.0f p50=%v p95=%v p99=%v errs=%d\n", tgt.name, workers, 32, "json", r32j.rps, r32j.p50.Round(time.Microsecond), r32j.p95.Round(time.Microsecond), r32j.p99.Round(time.Microsecond), r32j.errs)
				if len(r32j.sampleErrs) > 0 {
					fmt.Printf("  ERRS: %s\n", strings.Join(r32j.sampleErrs, " | "))
				}
			}
			srv.stop()
		}
	}

	idleCounts := []int{1000, *idleMax}
	if err := measureIdleRSS(*pillBin, "pill_eventloop_w2", []string{"--mode=eventloop", "--workers=2"}, idleCounts); err != nil {
		fmt.Fprintf(os.Stderr, "idle rss pill failed: %v\n", err)
		os.Exit(1)
	}
	if err := measureIdleRSS(*goBin, "go_net_http_w2", []string{"--mode=eventloop", "--workers=2"}, idleCounts); err != nil {
		fmt.Fprintf(os.Stderr, "idle rss go failed: %v\n", err)
		os.Exit(1)
	}

	if err := runMalformedFuzz(*pillBin, *fuzzCases); err != nil {
		fmt.Fprintf(os.Stderr, "fuzz failed: %v\n", err)
		os.Exit(1)
	}
}
