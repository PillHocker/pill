// benchmarks/linux/count_bytes_lt11.go: count_bytes with '< 11' instead of '== 10'; same answer on this data

package main

import "os"

//go:noinline
func countNL(buf []byte) int64 {
	var cnt int64
	for _, b := range buf {
		if b < 11 {
			cnt++
		}
	}
	return cnt
}
func main() {
	const n = 4 * 1024 * 1024
	buf := make([]byte, n)
	for i := 0; i < n; i++ {
		if i%64 == 63 {
			buf[i] = '\n'
		} else {
			buf[i] = 'a'
		}
	}
	var t int64
	for r := 0; r < 32; r++ {
		t += countNL(buf)
	}
	os.Exit(int(t % 251))
}
