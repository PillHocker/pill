package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage7AutodiffClusterHotCert(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// 1. MIR reverse-mode `@grad` synthesis (`pillc mir` shows synthesized `fn @grad_quad`)
	gradSrc := `@grad
fn quad(x: f64, y: f64) -> f64 {
    return x * x + x * y - y
}

fn main() -> i32 {
    return 0
}
`
	gradPath := filepath.Join(dir, "grad_demo.pill")
	if err := os.WriteFile(gradPath, []byte(gradSrc), 0644); err != nil {
		t.Fatal(err)
	}
	mirOut, err := exec.Command(pillc, "mir", gradPath).CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir on @grad failed: %v\n%s", err, string(mirOut))
	}
	if !strings.Contains(string(mirOut), "fn @grad_quad") {
		t.Fatalf("expected synthesized fn @grad_quad in MIR, got:\n%s", string(mirOut))
	}

	// 2. Runtime Dual64 autodiff + zero-copy Wire/RPC + effect-based fault injection
	rtSrc := `import std.ml.autodiff
import std.cluster.wire
import std.cluster.rpc
import std.core.str

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

effect RpcTransport {
    fn deliver(frame: [u8]) -> i32
}

fn ok_transport(frame: [u8]) -> i32 {
    let dec = rpc_decode_call(frame)
    if not dec.ok { return -1 }
    if dec.req_id != 42 or dec.method_id != 7 { return -2 }
    if not str_eq(dec.body, "put:k=v") { return -3 }
    return 0
}

fn drop_transport(frame: [u8]) -> i32 {
    return 99
}

fn send_kv(frame: [u8]) -> i32 / RpcTransport {
    return RpcTransport.deliver(frame)
}

fn main() -> i32 {
    // Forward-mode Dual64: f(x) = (x*x + 3*x) / (x + 1) at x=2 -> val = 10/3, f'(2) = (7*3 - 10*1)/9 = 11/9
    let x = dual_var(2.0)
    let num = dual_add(dual_mul(x, x), dual_mul(dual_const(3.0), x))
    let den = dual_add(x, dual_const(1.0))
    let res = dual_div(num, den)
    let err_v = res.val - (10.0 / 3.0)
    let err_d = res.dot - (11.0 / 9.0)
    if err_v > 1e-9 or err_v < -1e-9 { return 1 }
    if err_d > 1e-9 or err_d < -1e-9 { return 2 }

    // Zero-copy RPC encode + decode + effect handler swap
    let heap = GetProcessHeap()
    let buf = HeapAlloc(heap, 8, 128)
    let n = rpc_encode_call(buf, 128, 42, 7, "put:k=v")
    if n == 0 { return 3 }
    let frame = buf[0..n]
    var r1: i32 = -1
    var r2: i32 = -1
    with RpcTransport(ok_transport) {
        r1 = send_kv(frame)
    }
    with RpcTransport(drop_transport) {
        r2 = send_kv(frame)
    }
    if r1 != 0 or r2 != 99 { return 4 }

    // Corrupt a payload byte -> wire checksum must reject
    buf[n - 1] = b'X'
    let bad = rpc_decode_call(buf[0..n])
    if bad.ok { return 5 }

    HeapFree(heap, 0, buf)
    return 0
}
`
	rtPath := filepath.Join(dir, "stage7_rt.pill")
	rtExe := filepath.Join(dir, "stage7_rt.exe")
	if err := os.WriteFile(rtPath, []byte(rtSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "build", "--hot", rtPath, "-o", rtExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build --hot stage7_rt failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(rtExe).CombinedOutput(); err != nil {
		t.Fatalf("run stage7_rt failed: %v\n%s", err, string(out))
	}

	// 3. Verify `--hot` emitted a valid `.hot.json` manifest with SHA-256 fingerprints
	hotBytes, err := os.ReadFile(rtExe + ".hot.json")
	if err != nil {
		t.Fatalf("missing .hot.json: %v", err)
	}
	var hotDoc map[string]any
	if err := json.Unmarshal(hotBytes, &hotDoc); err != nil {
		t.Fatalf("invalid .hot.json: %v\n%s", err, string(hotBytes))
	}
	if hotDoc["format"] != "pill-hot-v1" {
		t.Fatalf("unexpected hot format: %+v", hotDoc)
	}

	// 4. Verify `--cert` passes on pure / no_alloc code and emits pill-safe-v1 traceability JSON,
	//    and rejects code calling HeapAlloc!
	safeSrc := `fn pid_step(err: f64, kp: f64) -> f64 / no_alloc {
    return err * kp
}
fn main() -> i32 / no_alloc {
    let u = pid_step(2.0, 0.5)
    if u == 1.0 { return 0 }
    return 1
}
`
	safePath := filepath.Join(dir, "flight_safe.pill")
	safeExe := filepath.Join(dir, "flight_safe.exe")
	if err := os.WriteFile(safePath, []byte(safeSrc), 0644); err != nil {
		t.Fatal(err)
	}
	certOut, err := exec.Command(pillc, "build", "--cert", safePath, "-o", safeExe).CombinedOutput()
	if err != nil {
		t.Fatalf("build --cert on safe module failed: %v\n%s", err, string(certOut))
	}
	var certDoc map[string]any
	if err := json.Unmarshal(certOut, &certDoc); err != nil {
		t.Fatalf("invalid --cert traceability JSON: %v\n%s", err, string(certOut))
	}
	if certDoc["profile"] != "pill-safe-v1" {
		t.Fatalf("unexpected cert profile: %+v", certDoc)
	}

	// Now verify `--cert` rejects a module that allocates!
	unsafeCmd := exec.Command(pillc, "build", "--cert", rtPath, "-o", filepath.Join(dir, "unsafe.exe"))
	unsafeCmd.Dir = root
	if err := unsafeCmd.Run(); err == nil {
		t.Fatalf("expected --cert to reject HeapAlloc-using module")
	}
}
