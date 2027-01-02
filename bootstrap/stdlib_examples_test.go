package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Every shipped stdlib module and example must type-check, and the user-facing ones must run correctly.
func TestStdlibModulesAndExamples(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	// std.* imports resolve against the working directory, so run pillc from the repo root.
	runPillc := func(args ...string) ([]byte, error) {
		cmd := exec.Command(pillc, args...)
		cmd.Dir = ".."
		return cmd.CombinedOutput()
	}

	var stdlibFiles []string
	if err := filepath.WalkDir("../stdlib", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".pill") {
			stdlibFiles = append(stdlibFiles, path)
		}
		return nil
	}); err != nil || len(stdlibFiles) == 0 {
		t.Fatalf("failed walking ../stdlib (count=%d, err=%v)", len(stdlibFiles), err)
	}
	examples, err := filepath.Glob("../examples/*.pill")
	if err != nil || len(examples) == 0 {
		t.Fatalf("no files match ../examples/*.pill (err=%v)", err)
	}
	for _, f := range append(stdlibFiles, examples...) {
		if out, err := runPillc("check", strings.TrimPrefix(filepath.ToSlash(f), "../")); err != nil {
			t.Errorf("check %s failed: %v\n%s", f, err, out)
		}
	}

	vecProg := filepath.Join(dir, "vec.pill")
	if err := os.WriteFile(vecProg, []byte(`import std.core.io { * }
import std.core.arena { * }
import std.alloc.hashmap { * }
import std.alloc.vec { * }

fn main() -> i32 {
	var a = vec_i64_new(1)
	var b = vec_i32_new(1)
	var i: i64 = 0
	while i < 100 {
		vec_i64_push(inout a, i * i)
		vec_i32_push(inout b, i32(i) - 50)
		i += 1
	}
	var sum: i64 = 0
	var j: usize = 0
	while j < vec_i64_len(a) {
		sum += vec_i64_get(a, j) + i64(vec_i32_get(b, j))
		j += 1
	}
	println_i64(sum)
	print_i64(0 - 9223372036854775807 - 1)
	print(" ")
	print_u64_digits(18446744073709551615)
	print(" ")
	println_bool(vec_i64_len(a) == vec_i32_len(b))
	vec_i64_free(sink a)
	vec_i32_free(sink b)
	return 0
}
`), 0644); err != nil {
		t.Fatal(err)
	}

	runs := []struct{ src, want string }{
		{"examples/hello.pill", "Hello, world!\n"},
		{"examples/basics.pill", "=== Pill Basics ===\npoint: (3, 4)\nsum(1..100) = 5050\nrect area(6, 7) = 42\nis_even(42) = true\ngcd(48, 18) = 6\n"},
		{vecProg, "328300\n-9223372036854775808 18446744073709551615 true\n"},
	}
	for _, r := range runs {
		for _, backend := range []string{"--mir", "--ast"} {
			exe := filepath.Join(dir, strings.TrimSuffix(filepath.Base(r.src), ".pill")+backend+".exe")
			if out, err := runPillc("build", backend, r.src, "-o", exe); err != nil {
				t.Errorf("build %s %s failed: %v\n%s", backend, r.src, err, out)
				continue
			}
			out, err := exec.Command(exe).Output()
			if err != nil || string(out) != r.want {
				t.Errorf("%s %s: err=%v, stdout %q, want %q", r.src, backend, err, out, r.want)
			}
		}
	}
}
