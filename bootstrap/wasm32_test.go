package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWasm32Backend(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@noinline
fn fib(n: i64) -> i64 {
    if n < 2 { return n }
    return fib(n - 1) + fib(n - 2)
}

@noinline
fn sum_range(n: i64) -> i64 {
    var acc: i64 = 0
    for i in 0..=n {
        acc += i
    }
    return acc
}

fn main() -> i32 {
    return i32(fib(10) + sum_range(10))
}
`
	srcPath := filepath.Join(dir, "demo.pill")
	wasmPath := filepath.Join(dir, "demo.wasm")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", "--target=wasm32", srcPath, "-o", wasmPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=wasm32 failed: %v\n%s", err, string(out))
	}
	data, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 32 || !bytes.Equal(data[:8], []byte{0x00, 'a', 's', 'm', 1, 0, 0, 0}) {
		t.Fatalf("invalid WASM header: %x", data[:8])
	}
	if len(data) >= 8192 {
		t.Fatalf("expected compact < 8 KB wasm binary, got %d bytes", len(data))
	}

	// Execute real WebAssembly module via Node.js if installed!
	if nodePath, err := exec.LookPath("node"); err == nil {
		js := `const fs = require('fs');
const bytes = fs.readFileSync(process.argv[1]);
WebAssembly.instantiate(bytes).then(({instance}) => {
  const r = instance.exports.main();
  const f = instance.exports.fib(10n);
  const s = instance.exports.sum_range(10n);
  console.log('MAIN=' + r + ' FIB=' + f + ' SUM=' + s);
}).catch(e => { console.error(e); process.exit(1); });
`
		out, err := exec.Command(nodePath, "-e", js, wasmPath).CombinedOutput()
		if err != nil {
			t.Fatalf("Node WebAssembly execution failed: %v\n%s", err, string(out))
		}
		if !strings.Contains(string(out), "MAIN=110 FIB=55 SUM=55") {
			t.Fatalf("unexpected WASM execution output: %s", string(out))
		}
	}
}
