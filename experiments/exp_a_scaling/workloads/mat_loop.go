// experiments/exp_a_scaling/workloads/mat_loop.go: scaled integer multiply-accumulate loop (base: 200 x 256 x 256)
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
func matLoopKernel(er, ei, ej, seed int64) int64 {
	var acc int64
	for r := int64(0); r < er; r++ {
		for i := int64(0); i < ei; i++ {
			for j := int64(0); j < ej; j++ {
				a := (i*3 + r + seed) & 127
				b := (j*5 + r + seed) & 127
				acc += a*b + (a ^ b)
			}
		}
	}
	return acc
}

func main() {
	num := argU64(1, 1)
	den := argU64(2, 1)
	warmup := argU64(3, 0)
	iters := argU64(4, 1)
	seed := int64(argU64(5, 0))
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
	er := int64((200 * num) / den)
	ei := int64(256)
	ej := int64(256)
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		acc := matLoopKernel(er, ei, ej, seed)
		Sink = acc
		lastChk = uint64(acc)
	}

	for it := uint64(0); it < iters; it++ {
		t0 := time.Now()
		acc := matLoopKernel(er, ei, ej, seed)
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
