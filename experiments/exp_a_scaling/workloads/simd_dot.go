// experiments/exp_a_scaling/workloads/simd_dot.go: scaled i32 dot product (base: 2,000 x 16,384)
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
func dotRound(xs []int32, ys []int32) int64 {
	var sum int32
	for i := range xs {
		sum += xs[i] * ys[i]
	}
	return int64(sum)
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
	n := int((16384 * num) / den)
	xs := make([]int32, n)
	ys := make([]int32, n)
	for i := 0; i < n; i++ {
		iu := uint64(i)
		xs[i] = int32((iu*3 + 1 + seed) & 31)
		ys[i] = int32((iu*5 + 2 + seed) & 31)
	}
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		var acc int64
		for r := 0; r < 2000; r++ {
			acc += dotRound(xs, ys)
		}
		Sink = acc
		lastChk = uint64(acc)
	}

	for it := uint64(0); it < iters; it++ {
		t0 := time.Now()
		var acc int64
		for r := 0; r < 2000; r++ {
			acc += dotRound(xs, ys)
		}
		Sink = acc
		dt := time.Since(t0).Nanoseconds()
		recNs[it] = dt
		recChk[it] = uint64(acc)
		lastChk = uint64(acc)
	}

	fmt.Printf("SETUP_NS %d\n", setupNs)
	for it := uint64(0); it < iters; it++ {
		fmt.Printf("ITER %d %d %d\n", it, recNs[it], recChk[it])
	}
	fmt.Printf("DONE %d\n", lastChk)
}
