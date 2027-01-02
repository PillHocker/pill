package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func pgReadMsg(r io.Reader) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	mlen := int(binary.BigEndian.Uint32(hdr[1:5]))
	if mlen < 4 || mlen > 1048576 {
		return 0, nil, fmt.Errorf("bad pg message len %d", mlen)
	}
	body := make([]byte, mlen-4)
	if len(body) > 0 {
		if _, err := io.ReadFull(r, body); err != nil {
			return 0, nil, err
		}
	}
	return hdr[0], body, nil
}

func pgSendQuery(w io.Writer, sql string) error {
	payload := append([]byte(sql), 0)
	var hdr [5]byte
	hdr[0] = 'Q'
	binary.BigEndian.PutUint32(hdr[1:5], uint32(4+len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func pgSendRaw(w io.Writer, msgType byte, payload []byte) error {
	var hdr [5]byte
	hdr[0] = msgType
	binary.BigEndian.PutUint32(hdr[1:5], uint32(4+len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}

func pgRunWireSession(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	// 1. Send SSLRequest (80877103) and expect 'N'
	var sslReq [8]byte
	binary.BigEndian.PutUint32(sslReq[0:4], 8)
	binary.BigEndian.PutUint32(sslReq[4:8], 80877103)
	if _, err := conn.Write(sslReq[:]); err != nil {
		t.Fatalf("write SSLRequest: %v", err)
	}
	var sslAns [1]byte
	if _, err := io.ReadFull(conn, sslAns[:]); err != nil || sslAns[0] != 'N' {
		t.Fatalf("expected SSL reply 'N', got %q err=%v", sslAns, err)
	}

	// 2. StartupMessage v3.0
	params := []byte("user\x00pill\x00database\x00pilldb\x00\x00")
	var start [8]byte
	binary.BigEndian.PutUint32(start[0:4], uint32(8+len(params)))
	binary.BigEndian.PutUint32(start[4:8], 196608)
	if _, err := conn.Write(append(start[:], params...)); err != nil {
		t.Fatalf("write StartupMessage: %v", err)
	}
	gotAuth := false
	gotReady := false
	for !gotReady {
		mt, body, err := pgReadMsg(conn)
		if err != nil {
			t.Fatalf("startup read: %v", err)
		}
		if mt == 'R' && len(body) == 4 && binary.BigEndian.Uint32(body) == 0 {
			gotAuth = true
		} else if mt == 'Z' && len(body) == 1 && body[0] == 'I' {
			gotReady = true
		}
	}
	if !gotAuth {
		t.Fatal("missing AuthenticationOk")
	}

	execQ := func(sql string) ([][]string, string, byte, string) {
		if err := pgSendQuery(conn, sql); err != nil {
			t.Fatalf("send %q: %v", sql, err)
		}
		var rows [][]string
		var cmdTag string
		var errMsg string
		for {
			mt, body, err := pgReadMsg(conn)
			if err != nil {
				t.Fatalf("read after %q: %v", sql, err)
			}
			switch mt {
			case 'D':
				ncol := int(binary.BigEndian.Uint16(body[0:2]))
				pos := 2
				row := make([]string, ncol)
				for c := 0; c < ncol; c++ {
					clen := int(int32(binary.BigEndian.Uint32(body[pos : pos+4])))
					pos += 4
					if clen >= 0 {
						row[c] = string(body[pos : pos+clen])
						pos += clen
					}
				}
				rows = append(rows, row)
			case 'C':
				cmdTag = strings.TrimRight(string(body), "\x00")
			case 'E':
				errMsg = string(body)
			case 'Z':
				return rows, cmdTag, body[0], errMsg
			}
		}
	}

	if _, tag, st, em := execQ("CREATE TABLE orders (g INT, amt INT)"); em != "" || tag != "CREATE TABLE" || st != 'I' {
		t.Fatalf("CREATE failed tag=%q st=%c em=%q", tag, st, em)
	}
	if _, _, st, em := execQ("BEGIN"); em != "" || st != 'T' {
		t.Fatalf("BEGIN failed st=%c em=%q", st, em)
	}
	if _, _, st, em := execQ("INSERT INTO orders VALUES (1, 999)"); em != "" || st != 'T' {
		t.Fatalf("INSERT in tx failed st=%c em=%q", st, em)
	}
	if _, _, st, em := execQ("ROLLBACK"); em != "" || st != 'I' {
		t.Fatalf("ROLLBACK failed st=%c em=%q", st, em)
	}
	// Multi-statement batch
	if _, _, st, em := execQ("INSERT INTO orders VALUES (1, 10); INSERT INTO orders VALUES (1, 25); INSERT INTO orders VALUES (2, 7)"); em != "" || st != 'I' {
		t.Fatalf("multi INSERT failed st=%c em=%q", st, em)
	}
	rows, tag, st, em := execQ("SELECT g, SUM(amt), COUNT(*) FROM orders GROUP BY g ORDER BY g ASC")
	if em != "" || st != 'I' || tag != "SELECT 2" || len(rows) != 2 {
		t.Fatalf("GROUP BY failed rows=%v tag=%q st=%c em=%q", rows, tag, st, em)
	}
	if strings.Join(rows[0], ",") != "1,35,2" || strings.Join(rows[1], ",") != "2,7,1" {
		t.Fatalf("unexpected GROUP BY rows: %v", rows)
	}
	// _pill_metrics inspection
	mrows, _, st, em := execQ("SELECT * FROM _pill_metrics")
	if em != "" || st != 'I' || len(mrows) < 20 {
		t.Fatalf("_pill_metrics failed rows=%d st=%c em=%q", len(mrows), st, em)
	}
	// Syntax error recovery
	_, _, st, em = execQ("BOGUS SQL SYNTAX")
	if em == "" || st != 'I' {
		t.Fatalf("expected error recovery, got st=%c em=%q", st, em)
	}
	// Catalog / SHOW / version() / CREATE INDEX / INNER JOIN / NULL
	vrows, _, st, em := execQ("SELECT version()")
	if em != "" || st != 'I' || len(vrows) != 1 || !strings.Contains(vrows[0][0], "pilldb") {
		t.Fatalf("version() failed rows=%v st=%c em=%q", vrows, st, em)
	}
	srows, _, st, em := execQ("SHOW server_version")
	if em != "" || st != 'I' || len(srows) != 1 {
		t.Fatalf("SHOW failed rows=%v st=%c em=%q", srows, st, em)
	}
	trows, _, st, em := execQ("SELECT * FROM pg_catalog.pg_tables")
	if em != "" || st != 'I' || len(trows) < 2 {
		t.Fatalf("pg_tables failed rows=%v st=%c em=%q", trows, st, em)
	}
	if _, tag, st, em := execQ("CREATE INDEX idx_orders_g ON orders (g)"); em != "" || tag != "CREATE INDEX" || st != 'I' {
		t.Fatalf("CREATE INDEX failed tag=%q st=%c em=%q", tag, st, em)
	}
	// Extended Query Protocol: Parse/Bind/Describe/Execute with $1/$2 escaping & NULL (-1)
	var pbuf bytes.Buffer
	pbuf.WriteString("ins_u\x00INSERT INTO ext_t VALUES ($1, $2)\x00")
	_ = binary.Write(&pbuf, binary.BigEndian, uint16(0))
	if _, _, st, em := execQ("CREATE TABLE ext_t (id INT, note TEXT)"); em != "" || st != 'I' {
		t.Fatalf("CREATE ext_t failed st=%c em=%q", st, em)
	}
	if err := pgSendRaw(conn, 'P', pbuf.Bytes()); err != nil {
		t.Fatalf("send Parse: %v", err)
	}
	if err := pgSendRaw(conn, 'S', nil); err != nil {
		t.Fatalf("send Sync: %v", err)
	}
	if mt, _, err := pgReadMsg(conn); err != nil || mt != '1' {
		t.Fatalf("expected ParseComplete '1', got %c err=%v", mt, err)
	}
	if mt, _, err := pgReadMsg(conn); err != nil || mt != 'Z' {
		t.Fatalf("expected ReadyForQuery 'Z', got %c err=%v", mt, err)
	}
	bindAndExec := func(idStr string, note *string) {
		var bbuf bytes.Buffer
		bbuf.WriteString("\x00ins_u\x00")
		_ = binary.Write(&bbuf, binary.BigEndian, uint16(0)) // param fmt codes
		_ = binary.Write(&bbuf, binary.BigEndian, uint16(2)) // 2 params
		_ = binary.Write(&bbuf, binary.BigEndian, int32(len(idStr)))
		bbuf.WriteString(idStr)
		if note == nil {
			_ = binary.Write(&bbuf, binary.BigEndian, int32(-1))
		} else {
			_ = binary.Write(&bbuf, binary.BigEndian, int32(len(*note)))
			bbuf.WriteString(*note)
		}
		_ = binary.Write(&bbuf, binary.BigEndian, uint16(0)) // result fmt codes
		_ = pgSendRaw(conn, 'B', bbuf.Bytes())
		_ = pgSendRaw(conn, 'E', append([]byte("\x00"), 0, 0, 0, 0))
		_ = pgSendRaw(conn, 'S', nil)
		for {
			mt, body, err := pgReadMsg(conn)
			if err != nil {
				t.Fatalf("ext read: %v", err)
			}
			if mt == 'E' {
				t.Fatalf("ext error: %q", string(body))
			}
			if mt == 'Z' {
				return
			}
		}
	}
	ob := "O'Brien; DROP TABLE orders"
	bindAndExec("1", &ob)
	bindAndExec("2", nil)
	// Verify quote-escaped injection attempt landed safely as data and NULL survived with -1 length!
	var qbuf bytes.Buffer
	qbuf.WriteString("\x00SELECT id, note FROM ext_t ORDER BY id ASC\x00")
	_ = binary.Write(&qbuf, binary.BigEndian, uint16(0))
	_ = pgSendRaw(conn, 'P', qbuf.Bytes())
	var bq bytes.Buffer
	bq.WriteString("p1\x00\x00")
	_ = binary.Write(&bq, binary.BigEndian, uint16(0))
	_ = binary.Write(&bq, binary.BigEndian, uint16(0))
	_ = binary.Write(&bq, binary.BigEndian, uint16(0))
	_ = pgSendRaw(conn, 'B', bq.Bytes())
	_ = pgSendRaw(conn, 'D', []byte("Pp1\x00"))
	_ = pgSendRaw(conn, 'E', append([]byte("p1\x00"), 0, 0, 0, 1)) // max_rows = 1 -> PortalSuspended!
	_ = pgSendRaw(conn, 'E', append([]byte("p1\x00"), 0, 0, 0, 0)) // remaining row -> CommandComplete!
	_ = pgSendRaw(conn, 'C', []byte("Sp1\x00"))
	_ = pgSendRaw(conn, 'S', nil)
	gotSuspended := false
	var extNullLen int32 = 0
	var extRow1Note string
	for {
		mt, body, err := pgReadMsg(conn)
		if err != nil {
			t.Fatalf("ext select read: %v", err)
		}
		if mt == 's' {
			gotSuspended = true
		} else if mt == 'D' {
			pos := 2
			l0 := int32(binary.BigEndian.Uint32(body[pos : pos+4]))
			pos += 4
			idVal := string(body[pos : pos+int(l0)])
			pos += int(l0)
			l1 := int32(binary.BigEndian.Uint32(body[pos : pos+4]))
			pos += 4
			if idVal == "1" && l1 >= 0 {
				extRow1Note = string(body[pos : pos+int(l1)])
			} else if idVal == "2" {
				extNullLen = l1
			}
		} else if mt == 'Z' {
			break
		} else if mt == 'E' {
			t.Fatalf("ext select err: %q", string(body))
		}
	}
	if !gotSuspended || extRow1Note != ob || extNullLen != -1 {
		t.Fatalf("extended select mismatch suspended=%v note=%q nullLen=%d", gotSuspended, extRow1Note, extNullLen)
	}
	// Terminate ('X')
	var term [5]byte
	term[0] = 'X'
	binary.BigEndian.PutUint32(term[1:5], 4)
	_, _ = conn.Write(term[:])
}

func startServerAndWaitPort(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	lineCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			lineCh <- strings.TrimSpace(sc.Text())
		} else {
			lineCh <- ""
		}
	}()
	select {
	case line := <-lineCh:
		if !strings.HasPrefix(line, "PORT=") {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			t.Fatalf("expected PORT=<n>, got %q", line)
		}
		portStr := strings.TrimPrefix(line, "PORT=")
		if _, err := strconv.Atoi(portStr); err != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			t.Fatalf("invalid port %q: %v", portStr, err)
		}
		return portStr
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		t.Fatal("timed out waiting for server PORT=")
		return ""
	}
}

func TestMilestone5PgwireServerAndPsqlE2EWinAndLinux(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs root: %v", err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}
	serverSrc := filepath.Join(repoRoot, "examples", "pilldb_server.pill")
	tmpDir := t.TempDir()

	// 1. Windows MIR server + wire-protocol client + live psql.exe (both default SSLRequest and PGSSLMODE=disable)
	psqlPath, psqlErr := exec.LookPath("psql")
	if psqlErr != nil {
		t.Fatalf("psql not found on Windows PATH (expected PostgreSQL client): %v", psqlErr)
	}
	for _, chkMem := range []bool{false, true} {
		label := "win"
		args := []string{"build", serverSrc}
		if chkMem {
			label = "win_chk"
			args = []string{"build", "--check-memory", serverSrc}
		}
		exe := filepath.Join(tmpDir, "pilldb_server_"+label+".exe")
		args = append(args, "-o", exe)
		bcmd := exec.Command(pillc, args...)
		bcmd.Dir = repoRoot
		if out, err := bcmd.CombinedOutput(); err != nil {
			t.Fatalf("%s server build failed: %v\n%s", label, err, out)
		}

		maxConns := "1"
		if !chkMem {
			maxConns = "3"
		}
		scmd := exec.Command(exe, "--port", "0", "--max-conns", maxConns, "--timeout-ms", "15000")
		port := startServerAndWaitPort(t, scmd)
		defer func(c *exec.Cmd) {
			if c.Process != nil {
				_ = c.Process.Kill()
				_, _ = c.Process.Wait()
			}
		}(scmd)

		addr := "127.0.0.1:" + port
		pgRunWireSession(t, addr)

		if !chkMem {
			// Live psql.exe E2E #1: default SSL negotiation (tests SSLRequest -> 'N' fallback)
			sql1 := "CREATE TABLE t_psql (grp INT, val INT); BEGIN; INSERT INTO t_psql VALUES (10, 40); INSERT INTO t_psql VALUES (10, 60); INSERT INTO t_psql VALUES (20, 5); COMMIT; SELECT grp, SUM(val), COUNT(*) FROM t_psql GROUP BY grp ORDER BY grp ASC;"
			pcmd := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", port, "-U", "pill", "-d", "pilldb", "-t", "-A", "-c", sql1)
			pcmd.Env = append(os.Environ(), "PGCONNECT_TIMEOUT=5")
			out, err := pcmd.CombinedOutput()
			if err != nil {
				t.Fatalf("live psql (default ssl) failed: %v\n%s", err, out)
			}
			got := strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n"))
			if !strings.Contains(got, "10|100|2") || !strings.Contains(got, "20|5|1") {
				t.Fatalf("unexpected psql output:\n%s", got)
			}

			// Live psql.exe E2E #2: PGSSLMODE=disable inspecting _pill_metrics
			pcmd2 := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", port, "-U", "pill", "-d", "pilldb", "-t", "-A", "-c", "SELECT * FROM _pill_metrics;")
			pcmd2.Env = append(os.Environ(), "PGSSLMODE=disable", "PGCONNECT_TIMEOUT=5")
			out2, err := pcmd2.CombinedOutput()
			if err != nil {
				t.Fatalf("live psql (sslmode=disable) failed: %v\n%s", err, out2)
			}
			got2 := string(out2)
			if !strings.Contains(got2, "jit_compiles|") || !strings.Contains(got2, "pgwire_connections|") {
				t.Fatalf("missing metrics in psql output:\n%s", got2)
			}
		}

		// Server should exit cleanly once max_conns served.
		if err := scmd.Wait(); err != nil {
			t.Fatalf("%s server exit error: %v", label, err)
		}
		// Verify port is no longer listening.
		if c, err := net.DialTimeout("tcp", addr, 250*time.Millisecond); err == nil {
			c.Close()
			t.Fatalf("%s server left port %s open", label, addr)
		}
	}

	// 1b. Windows SCRAM-SHA-256 auth + live psql.exe 18 (valid password, wrong password, \bind Extended Query)
	winExe := filepath.Join(tmpDir, "pilldb_server_win.exe")
	acmd := exec.Command(winExe, "--port", "0", "--max-conns", "3", "--timeout-ms", "15000", "--password", "pill_s3cr3t")
	aport := startServerAndWaitPort(t, acmd)
	defer func() {
		if acmd.Process != nil {
			_ = acmd.Process.Kill()
			_, _ = acmd.Process.Wait()
		}
	}()
	// Valid password + \bind Extended Query protocol via psql.exe 18
	pGood := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", aport, "-U", "pill", "-d", "pilldb", "-t", "-A", "-v", "ON_ERROR_STOP=1")
	pGood.Env = append(os.Environ(), "PGPASSWORD=pill_s3cr3t", "PGCONNECT_TIMEOUT=5")
	pGood.Stdin = strings.NewReader("CREATE TABLE sb (id INT, v INT);\nINSERT INTO sb VALUES ($1, $2) \\bind 7 42 \\g\nSELECT id, v FROM sb WHERE id = $1 \\bind 7 \\g\n")
	if out, err := pGood.CombinedOutput(); err != nil {
		t.Fatalf("live psql SCRAM+bind failed: %v\n%s", err, out)
	} else if !strings.Contains(strings.TrimSpace(string(out)), "7|42") {
		t.Fatalf("unexpected psql SCRAM+bind output:\n%s", out)
	}
	// Wrong password MUST fail authentication
	pBad := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", aport, "-U", "pill", "-d", "pilldb", "-c", "SELECT version();")
	pBad.Env = append(os.Environ(), "PGPASSWORD=wrong_pw", "PGCONNECT_TIMEOUT=5")
	if out, err := pBad.CombinedOutput(); err == nil {
		t.Fatalf("expected psql wrong password to fail, got success:\n%s", out)
	} else if !strings.Contains(strings.ToLower(string(out)), "password authentication failed") {
		t.Fatalf("unexpected wrong-password error:\n%s", out)
	}
	// Second valid session confirms server survived failed auth cleanly
	pOk2 := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", aport, "-U", "pill", "-d", "pilldb", "-t", "-A", "-c", "SELECT version();")
	pOk2.Env = append(os.Environ(), "PGPASSWORD=pill_s3cr3t", "PGCONNECT_TIMEOUT=5")
	if out, err := pOk2.CombinedOutput(); err != nil {
		t.Fatalf("post-bad-auth psql failed: %v\n%s", err, out)
	}
	if err := acmd.Wait(); err != nil {
		t.Fatalf("SCRAM server exit error: %v", err)
	}

	// 2. Linux ELF64 server inside WSL (SCRAM-SHA-256 + Extended Query + SQL features)
	if !wslAvailable() {
		t.Skip("WSL unavailable for Linux pgwire test")
	}
	linBin := filepath.Join(tmpDir, "pilldb_server_lin")
	bcmd := exec.Command(pillc, "build", "--target", "linux", serverSrc, "-o", linBin)
	bcmd.Dir = repoRoot
	if out, err := bcmd.CombinedOutput(); err != nil {
		t.Fatalf("linux server build failed: %v\n%s", err, out)
	}
	wslSrc := strings.ReplaceAll(linBin, `\`, `/`)
	shFile := filepath.Join(tmpDir, "run_pgsrv.sh")
	sh := "#!/usr/bin/env bash\nset -euo pipefail\nBIN=\"/tmp/m5_pgsrv_$$\"\ntrap 'rm -f \"$BIN\"' EXIT\ncp \"$(wslpath -u \"$1\")\" \"$BIN\"\nchmod +x \"$BIN\"\n\"$BIN\" --port 0 --max-conns 1 --timeout-ms 15000 --password linux_secret\n"
	os.WriteFile(shFile, []byte(sh), 0644)
	wslShOut, err := exec.Command("wsl", "wslpath", "-u", strings.ReplaceAll(shFile, `\`, `/`)).Output()
	if err != nil {
		t.Fatalf("wslpath pgsrv sh failed: %v", err)
	}
	lcmd := exec.Command("wsl", "bash", strings.TrimSpace(string(wslShOut)), wslSrc)
	lport := startServerAndWaitPort(t, lcmd)
	defer func() {
		if lcmd.Process != nil {
			_ = lcmd.Process.Kill()
			_, _ = lcmd.Process.Wait()
		}
	}()
	// Connect via Python inside WSL on 127.0.0.1 so loopback works regardless of WSL networking mode.
	pyClient := fmt.Sprintf(`
import socket, struct, sys, hashlib, hmac, base64, os
s = socket.create_connection(("127.0.0.1", %s), timeout=5)
s.settimeout(10)
def rfull(n):
    b = b""
    while len(b) < n:
        c = s.recv(n - len(b))
        if not c: raise RuntimeError("eof")
        b += c
    return b
def rmsg():
    h = rfull(5)
    t = chr(h[0]); l = struct.unpack("!I", h[1:5])[0]
    return t, rfull(l - 4)
def smsg(t, p=b""):
    s.sendall(t.encode() + struct.pack("!I", 4 + len(p)) + p)
def q(sql):
    smsg("Q", sql.encode() + b"\x00")
    rows = []; err = ""
    while True:
        t, b = rmsg()
        if t == "D":
            nc = struct.unpack("!H", b[:2])[0]; pos = 2; row = []
            for _ in range(nc):
                cl = struct.unpack("!i", b[pos:pos+4])[0]; pos += 4
                row.append(b[pos:pos+cl].decode() if cl >= 0 else None)
                if cl >= 0: pos += cl
            rows.append(row)
        elif t == "E":
            err = b.decode(errors="replace")
        elif t == "Z":
            return rows, chr(b[0]), err
# SSLRequest -> 'N'
s.sendall(struct.pack("!II", 8, 80877103))
assert rfull(1) == b"N"
params = b"user\x00pill\x00database\x00pilldb\x00\x00"
s.sendall(struct.pack("!II", 8 + len(params), 196608) + params)
# RFC 7677 SCRAM-SHA-256 handshake
t, b = rmsg()
assert t == "R" and struct.unpack("!I", b[:4])[0] == 10 and b"SCRAM-SHA-256" in b
cn = base64.b64encode(os.urandom(18)).decode()
cfb = f"n=pill,r={cn}"
cf = f"n,,{cfb}".encode()
smsg("p", b"SCRAM-SHA-256\x00" + struct.pack("!I", len(cf)) + cf)
t, b = rmsg()
assert t == "R" and struct.unpack("!I", b[:4])[0] == 11
sf = b[4:].decode()
kv = dict(part.split("=", 1) for part in sf.split(","))
sn = kv["r"]; salt = base64.b64decode(kv["s"]); iters = int(kv["i"])
assert sn.startswith(cn)
spw = hashlib.pbkdf2_hmac("sha256", b"linux_secret", salt, iters)
ck = hmac.new(spw, b"Client Key", hashlib.sha256).digest()
sk = hashlib.sha256(ck).digest()
srvk = hmac.new(spw, b"Server Key", hashlib.sha256).digest()
cfnp = f"c=biws,r={sn}"
am = f"{cfb},{sf},{cfnp}".encode()
csig = hmac.new(sk, am, hashlib.sha256).digest()
proof = base64.b64encode(bytes(a ^ b for a, b in zip(ck, csig))).decode()
smsg("p", f"{cfnp},p={proof}".encode())
t, b = rmsg()
assert t == "R" and struct.unpack("!I", b[:4])[0] == 12
exp_v = "v=" + base64.b64encode(hmac.new(srvk, am, hashlib.sha256).digest()).decode()
assert b[4:].decode() == exp_v, (b[4:], exp_v)
while rmsg()[0] != "Z": pass
# Simple + Extended Query + NULL + Catalog
assert q("CREATE TABLE t (g INT, v INT)")[2] == ""
assert q("BEGIN")[1] == "T"
assert q("INSERT INTO t VALUES (1, 50)")[2] == ""
assert q("ROLLBACK")[1] == "I"
assert q("INSERT INTO t VALUES (1, 10); INSERT INTO t VALUES (1, 20); INSERT INTO t VALUES (2, 7)")[2] == ""
rows, st, em = q("SELECT g, SUM(v), COUNT(*) FROM t GROUP BY g ORDER BY g ASC")
assert em == "" and st == "I" and rows == [["1", "30", "2"], ["2", "7", "1"]], (rows, st, em)
smsg("P", b"ps1\x00SELECT v FROM t WHERE g = $1\x00" + struct.pack("!H", 0))
smsg("B", b"\x00ps1\x00" + struct.pack("!HH", 0, 1) + struct.pack("!i", 1) + b"2" + struct.pack("!H", 0))
smsg("D", b"P\x00")
smsg("E", b"\x00" + struct.pack("!I", 0))
smsg("S")
ext_rows = []
while True:
    t, b = rmsg()
    if t == "D":
        cl = struct.unpack("!i", b[2:6])[0]
        ext_rows.append(b[6:6+cl].decode() if cl >= 0 else None)
    elif t == "E":
        raise RuntimeError(b.decode(errors="replace"))
    elif t == "Z":
        break
assert ext_rows == ["7"], ext_rows
mrows, st, em = q("SELECT * FROM _pill_metrics")
assert em == "" and len(mrows) >= 20
smsg("X")
s.close()
print("LINUX_PGWIRE_OK")
`, lport)
	wpy := exec.Command("wsl", "python3", "-")
	wpy.Stdin = bytes.NewBufferString(pyClient)
	if out, err := wpy.CombinedOutput(); err != nil {
		t.Fatalf("linux pgwire client failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), "LINUX_PGWIRE_OK") {
		t.Fatalf("unexpected linux pgwire output: %s", out)
	}
	if err := lcmd.Wait(); err != nil {
		t.Fatalf("linux server exit error: %v", err)
	}
}

func TestMilestone5PgwireTls13WindowsPsqlAndLinuxOpenSsl(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}
	serverSrc := filepath.Join(repoRoot, "examples", "pilldb_server.pill")
	tmpDir := t.TempDir()

	// 1. Windows live psql.exe 18.4 with --tls --require-tls --password
	psqlPath := `C:\Program Files\PostgreSQL\18\bin\psql.exe`
	if _, err := os.Stat(psqlPath); err == nil {
		winExe := filepath.Join(tmpDir, "pilldb_srv_tls.exe")
		bcmd := exec.Command(pillc, "build", serverSrc, "-o", winExe)
		bcmd.Dir = repoRoot
		if out, err := bcmd.CombinedOutput(); err != nil {
			t.Fatalf("win tls server build failed: %v\n%s", err, out)
		}
		scmd := exec.Command(winExe, "--port", "0", "--max-conns", "2", "--timeout-ms", "15000", "--password", "pill_s3cr3t", "--tls", "--require-tls")
		port := startServerAndWaitPort(t, scmd)
		defer func() {
			if scmd.Process != nil {
				_ = scmd.Process.Kill()
				_, _ = scmd.Process.Wait()
			}
		}()

		// (a) Plaintext sslmode=disable MUST be rejected by --require-tls
		pdis := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", port, "-U", "pill", "-d", "pilldb", "-c", "SELECT 1")
		pdis.Env = append(os.Environ(), "PGSSLMODE=disable", "PGPASSWORD=pill_s3cr3t")
		disOut, disErr := pdis.CombinedOutput()
		if disErr == nil || !strings.Contains(string(disOut), "TLS encryption is required") {
			t.Fatalf("expected sslmode=disable rejection, err=%v out=%s", disErr, string(disOut))
		}

		// (b) Encrypted sslmode=require + SCRAM-SHA-256 + \bind + OUTER JOIN + HAVING + TEXT index
		psqlScript := strings.Join([]string{
			"CREATE TABLE docs (id INT, author TEXT);",
			"INSERT INTO docs VALUES (1, 'O''Brien');",
			"INSERT INTO docs VALUES (2, 'Alice');",
			"CREATE INDEX idx_docs_author ON docs (author);",
			"SELECT id FROM docs WHERE author = 'o''brien';",
			"SELECT id FROM docs WHERE author = $1 \\bind 'O''Brien' \\g",
			"CREATE TABLE jl (id INT, tag TEXT);",
			"INSERT INTO jl VALUES (1, 'a');",
			"INSERT INTO jl VALUES (2, 'b');",
			"CREATE TABLE jr (id INT, val INT);",
			"INSERT INTO jr VALUES (2, 200);",
			"SELECT jl.id, jr.val FROM jl LEFT JOIN jr ON jl.id = jr.id ORDER BY jl.id ASC;",
			"CREATE TABLE hvt (g INT, v INT);",
			"INSERT INTO hvt VALUES (1, 10);",
			"INSERT INTO hvt VALUES (1, 20);",
			"INSERT INTO hvt VALUES (3, 40);",
			"INSERT INTO hvt VALUES (3, 50);",
			"SELECT g, SUM(v) FROM hvt GROUP BY g HAVING COUNT(*) >= 2 AND SUM(v) > 50;",
		}, "\n") + "\n"
		preq := exec.Command(psqlPath, "-h", "127.0.0.1", "-p", port, "-U", "pill", "-d", "pilldb", "-q", "-t", "-A", "-v", "ON_ERROR_STOP=1")
		preq.Env = append(os.Environ(), "PGSSLMODE=require", "PGPASSWORD=pill_s3cr3t")
		preq.Stdin = strings.NewReader(psqlScript)
		reqOut, reqErr := preq.CombinedOutput()
		if reqErr != nil {
			t.Fatalf("psql sslmode=require failed: %v\n%s", reqErr, string(reqOut))
		}
		got := strings.ReplaceAll(strings.TrimSpace(string(reqOut)), "\r\n", "\n")
		want := "1\n1\n1|\n2|200\n3|90"
		if got != want {
			t.Fatalf("psql TLS 1.3 output mismatch:\ngot:\n%s\nwant:\n%s", got, want)
		}
		if err := scmd.Wait(); err != nil {
			t.Fatalf("win tls server exit error: %v", err)
		}
	} else {
		t.Logf("Windows psql not found at %s; skipping Windows live psql TLS 1.3 check", psqlPath)
	}

	// 2. Linux ELF64 TLS 1.3 verified via WSL OpenSSL s_client + Python ssl (TLSv1.3) + optional WSL psql
	if !wslAvailable() {
		t.Skip("WSL unavailable for Linux TLS 1.3 verification")
	}
	linBin := filepath.Join(tmpDir, "pilldb_srv_tls_lin")
	bcmd := exec.Command(pillc, "build", "--target", "linux", serverSrc, "-o", linBin)
	bcmd.Dir = repoRoot
	if out, err := bcmd.CombinedOutput(); err != nil {
		t.Fatalf("linux tls server build failed: %v\n%s", err, out)
	}
	hasWslPsql := exec.Command("wsl", "which", "psql").Run() == nil
	maxConns := "2"
	if hasWslPsql {
		maxConns = "3"
	}
	wslSrc := strings.ReplaceAll(linBin, `\`, `/`)
	shFile := filepath.Join(tmpDir, "run_pgsrv_tls.sh")
	sh := "#!/usr/bin/env bash\nset -euo pipefail\nBIN=\"/tmp/m5_pgsrv_tls_$$\"\ntrap 'rm -f \"$BIN\"' EXIT\ncp \"$(wslpath -u \"$1\")\" \"$BIN\"\nchmod +x \"$BIN\"\n\"$BIN\" --port 0 --max-conns " + maxConns + " --timeout-ms 15000 --password linux_tls_secret --tls\n"
	os.WriteFile(shFile, []byte(sh), 0644)
	wslShOut, err := exec.Command("wsl", "wslpath", "-u", strings.ReplaceAll(shFile, `\`, `/`)).Output()
	if err != nil {
		t.Fatalf("wslpath pgsrv tls sh failed: %v", err)
	}
	lcmd := exec.Command("wsl", "bash", strings.TrimSpace(string(wslShOut)), wslSrc)
	lport := startServerAndWaitPort(t, lcmd)
	defer func() {
		if lcmd.Process != nil {
			_ = lcmd.Process.Kill()
			_, _ = lcmd.Process.Wait()
		}
	}()

	// (a) OpenSSL s_client -tls1_3 -starttls postgres
	osc := exec.Command("wsl", "bash", "-c", fmt.Sprintf("timeout 10 openssl s_client -tls1_3 -starttls postgres -connect 127.0.0.1:%s </dev/null 2>&1", lport))
	oscOut, oscErr := osc.CombinedOutput()
	oscText := string(oscOut)
	if oscErr != nil {
		t.Fatalf("openssl s_client failed: %v\n%s", oscErr, oscText)
	}
	oscUp := strings.ToUpper(oscText)
	for _, wantTok := range []string{"TLSV1.3", "TLS_CHACHA20_POLY1305_SHA256", "ED25519"} {
		if !strings.Contains(oscUp, wantTok) {
			t.Fatalf("openssl s_client missing %q:\n%s", wantTok, oscText)
		}
	}

	// (b) Python ssl TLSv1.3 + SCRAM-SHA-256 + Extended Query + OUTER JOIN / HAVING / TEXT index
	pyTls := fmt.Sprintf(`
import socket, ssl, struct, hashlib, hmac, base64, os
raw = socket.create_connection(("127.0.0.1", %s), timeout=5)
raw.settimeout(10)
raw.sendall(struct.pack("!II", 8, 80877103))
assert raw.recv(1) == b"S"
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
ctx.minimum_version = ssl.TLSVersion.TLSv1_3
ctx.maximum_version = ssl.TLSVersion.TLSv1_3
ctx.check_hostname = False
ctx.verify_mode = ssl.CERT_NONE
s = ctx.wrap_socket(raw, server_hostname="localhost")
assert s.version() == "TLSv1.3", s.version()
assert s.cipher()[0] == "TLS_CHACHA20_POLY1305_SHA256", s.cipher()
def rfull(n):
    b = b""
    while len(b) < n:
        c = s.recv(n - len(b))
        if not c: raise RuntimeError("eof")
        b += c
    return b
def rmsg():
    h = rfull(5)
    t = chr(h[0]); l = struct.unpack("!I", h[1:5])[0]
    return t, rfull(l - 4)
def smsg(t, p=b""):
    s.sendall(t.encode() + struct.pack("!I", 4 + len(p)) + p)
def q(sql):
    smsg("Q", sql.encode() + b"\x00")
    rows = []; err = ""
    while True:
        t, b = rmsg()
        if t == "D":
            nc = struct.unpack("!H", b[:2])[0]; pos = 2; row = []
            for _ in range(nc):
                cl = struct.unpack("!i", b[pos:pos+4])[0]; pos += 4
                row.append(b[pos:pos+cl].decode() if cl >= 0 else None)
                if cl >= 0: pos += cl
            rows.append(row)
        elif t == "E":
            err = b.decode(errors="replace")
        elif t == "Z":
            return rows, chr(b[0]), err
params = b"user\x00pill\x00database\x00pilldb\x00\x00"
s.sendall(struct.pack("!II", 8 + len(params), 196608) + params)
t, b = rmsg()
assert t == "R" and struct.unpack("!I", b[:4])[0] == 10
cn = base64.b64encode(os.urandom(18)).decode()
cfb = f"n=pill,r={cn}"
cf = f"n,,{cfb}".encode()
smsg("p", b"SCRAM-SHA-256\x00" + struct.pack("!I", len(cf)) + cf)
t, b = rmsg()
assert t == "R" and struct.unpack("!I", b[:4])[0] == 11
sf = b[4:].decode()
kv = dict(part.split("=", 1) for part in sf.split(","))
sn = kv["r"]; salt = base64.b64decode(kv["s"]); iters = int(kv["i"])
spw = hashlib.pbkdf2_hmac("sha256", b"linux_tls_secret", salt, iters)
ck = hmac.new(spw, b"Client Key", hashlib.sha256).digest()
sk = hashlib.sha256(ck).digest()
srvk = hmac.new(spw, b"Server Key", hashlib.sha256).digest()
cfnp = f"c=biws,r={sn}"
am = f"{cfb},{sf},{cfnp}".encode()
csig = hmac.new(sk, am, hashlib.sha256).digest()
proof = base64.b64encode(bytes(a ^ b for a, b in zip(ck, csig))).decode()
smsg("p", f"{cfnp},p={proof}".encode())
t, b = rmsg()
assert t == "R" and struct.unpack("!I", b[:4])[0] == 12
exp_v = "v=" + base64.b64encode(hmac.new(srvk, am, hashlib.sha256).digest()).decode()
assert b[4:].decode() == exp_v
while rmsg()[0] != "Z": pass
assert q("CREATE TABLE docs (id INT, author TEXT); INSERT INTO docs VALUES (1, 'O''Brien'); CREATE INDEX idx_a ON docs (author)")[2] == ""
rows, st, em = q("SELECT id FROM docs WHERE author = 'o''brien'")
assert em == "" and rows == [["1"]], (rows, em)
assert q("CREATE TABLE jl (id INT); INSERT INTO jl VALUES (1); INSERT INTO jl VALUES (2); CREATE TABLE jr (id INT, v INT); INSERT INTO jr VALUES (2, 200)")[2] == ""
rows, st, em = q("SELECT jl.id, jr.v FROM jl LEFT JOIN jr ON jl.id = jr.id ORDER BY jl.id ASC")
assert em == "" and rows == [["1", None], ["2", "200"]], (rows, em)
smsg("P", b"ps1\x00SELECT id FROM docs WHERE author = $1\x00" + struct.pack("!H", 0))
smsg("B", b"\x00ps1\x00" + struct.pack("!HH", 0, 1) + struct.pack("!i", 7) + b"O'Brien" + struct.pack("!H", 0))
smsg("D", b"P\x00")
smsg("E", b"\x00" + struct.pack("!I", 0))
smsg("S")
ext_rows = []
while True:
    t, b = rmsg()
    if t == "D":
        cl = struct.unpack("!i", b[2:6])[0]
        ext_rows.append(b[6:6+cl].decode() if cl >= 0 else None)
    elif t == "E":
        raise RuntimeError(b.decode(errors="replace"))
    elif t == "Z":
        break
assert ext_rows == ["1"], ext_rows
smsg("X")
s.close()
print("LINUX_TLS13_OK")
`, lport)
	wpy := exec.Command("wsl", "python3", "-")
	wpy.Stdin = bytes.NewBufferString(pyTls)
	if out, err := wpy.CombinedOutput(); err != nil {
		t.Fatalf("linux TLS 1.3 client failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), "LINUX_TLS13_OK") {
		t.Fatalf("unexpected linux TLS 1.3 output: %s", out)
	}

	// (c) Optional live WSL psql if installed
	if hasWslPsql {
		wpsql := exec.Command("wsl", "env", "PGSSLMODE=require", "PGPASSWORD=linux_tls_secret", "psql", "-h", "127.0.0.1", "-p", lport, "-U", "pill", "-d", "pilldb", "-t", "-A", "-c", "SELECT id FROM docs WHERE author = 'o''brien'")
		out, err := wpsql.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "1" {
			t.Fatalf("wsl psql TLS 1.3 failed: err=%v out=%s", err, string(out))
		}
	} else {
		t.Log("WSL psql not installed; skipped optional WSL psql TLS 1.3 check")
	}

	if err := lcmd.Wait(); err != nil {
		t.Fatalf("linux tls server exit error: %v", err)
	}
}
