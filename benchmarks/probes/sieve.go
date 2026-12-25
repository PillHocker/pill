// benchmarks/probes/sieve.go
package main

import "os"

//go:noinline
func sieve(p []byte) int64 {
	n := len(p)
	for i := 0; i < n; i++ {
		p[i] = 1
	}
	for k := 2; k*k < n; k++ {
		if p[k] != 0 {
			for j := k * k; j < n; j += k {
				p[j] = 0
			}
		}
	}
	var c int64 = 0
	for i := 2; i < n; i++ {
		c += int64(p[i])
	}
	return c
}

func main() {
	const n = 4000000
	p := make([]byte, n)
	var t int64 = 0
	for r := 0; r < 6; r++ {
		t += sieve(p)
	}
	os.Exit(int(t % 251))
}
