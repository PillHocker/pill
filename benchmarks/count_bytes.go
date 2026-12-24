package main

import (
	"fmt"
	"time"
)

//go:noinline
func countNL(buf []byte) int64 {
	var cnt int64
	for _, b := range buf {
		if b == '\n' {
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
	_ = countNL(buf)

	t0 := time.Now()
	var total int64
	for r := 0; r < 32; r++ {
		total += countNL(buf)
	}
	usPer4MB := time.Since(t0).Microseconds() / 32
	fmt.Printf("%d %d\n", usPer4MB, total)
}
