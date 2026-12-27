// experiments/exp_a_scaling/workloads/count_bytes.go: scaled newline counting (base: 4 MiB x 32 passes)
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

var Sink int64

func argU64(idx int, defv uint64) uint64 {
	if len(os.Args) <= idx {
		return defv
	}
	v, err := strconv.ParseUint(os.Args[idx], 10, 64)
	if err != nil {
		return defv
	}
	return v
}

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
	num := argU64(1, 1)
	den := argU64(2, 1)
	warmup := argU64(3, 0)
	iters := argU64(4, 1)
	seed := argU64(5, 0)
	if den == 0 {
		os.Exit(2)
	}

	recN := iters
	if recN == 0 {
		recN = 1
	}
	recNs := make([]int64, recN)
	recChk := make([]uint64, recN)

	s0 := time.Now()
	n := int((4194304 * num) / den)
	buf := make([]byte, n)
	for i := 0; i < n; i++ {
		if (uint64(i)+seed)%64 == 63 {
			buf[i] = '\n'
		} else {
			buf[i] = 'a'
		}
	}
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		var total int64
		for r := 0; r < 32; r++ {
			total += countNL(buf)
		}
		Sink = total
		lastChk = uint64(total)
	}

	for it := uint64(0); it < iters; it++ {
		t0 := time.Now()
		var total int64
		for r := 0; r < 32; r++ {
			total += countNL(buf)
		}
		Sink = total
		dt := time.Since(t0).Nanoseconds()
		recNs[it] = dt
		recChk[it] = uint64(total)
		lastChk = uint64(total)
	}

	fmt.Printf("SETUP_NS %d\n", setupNs)
	for it := uint64(0); it < iters; it++ {
		fmt.Printf("ITER %d %d %d\n", it, recNs[it], recChk[it])
	}
	fmt.Printf("DONE %d\n", lastChk)
}
