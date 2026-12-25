// benchmarks/probes/mix.go
package main

import "os"

func rotl(x uint64, k uint) uint64 { return (x << k) | (x >> (64 - k)) }

func main() {
	var a, b, c, d uint64 = 1, 2, 3, 4
	for i := 0; i < 20000000; i++ {
		a += b
		d = rotl(d^a, 32)
		c += d
		b = rotl(b^c, 24)
		a += b
		d = rotl(d^a, 16)
		c += d
		b = rotl(b^c, 63)
	}
	os.Exit(int((a ^ b ^ c ^ d) & 127))
}
