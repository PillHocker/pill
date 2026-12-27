// experiments/exp_a_scaling/workloads/matmul.go: scaled dense f64 matrix multiply (base: 128x128, scaled by element count)
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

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

func isqrtU64(x uint64) uint64 {
	var r uint64
	for (r+1)*(r+1) <= x {
		r++
	}
	return r
}

//go:noinline
func matmul(a, b, c []float64, n int) {
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			c[i*n+j] = 0.0
		}
		for k := 0; k < n; k++ {
			aik := a[i*n+k]
			bo := k * n
			co := i * n
			for j := 0; j < n; j++ {
				c[co+j] = c[co+j] + aik*b[bo+j]
			}
		}
	}
}

func sumChk(c []float64) uint64 {
	sum := 0.0
	for _, v := range c {
		sum = sum + v
	}
	return uint64(int64(sum * 64.0))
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
	targetElems := (16384 * num) / den
	rSqrt := isqrtU64(targetElems)
	nU64 := ((rSqrt + 2) / 4) * 4
	if nU64 < 4 {
		nU64 = 4
	}
	n := int(nU64)
	total := n * n
	a := make([]float64, total)
	b := make([]float64, total)
	c := make([]float64, total)
	for i := 0; i < total; i++ {
		iu := uint64(i)
		a[i] = float64((iu*7+3+seed)&31) * 0.125
		b[i] = float64((iu*11+5+seed)&31) * 0.125
	}
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		for r := 0; r < 4; r++ {
			matmul(a, b, c, n)
		}
		lastChk = sumChk(c)
	}

	for it := uint64(0); it < iters; it++ {
		t0 := time.Now()
		for r := 0; r < 4; r++ {
			matmul(a, b, c, n)
		}
		dt := time.Since(t0).Nanoseconds()
		chk := sumChk(c)
		recNs[it] = dt
		recChk[it] = chk
		lastChk = chk
	}

	fmt.Printf("SETUP_NS %d\n", setupNs)
	for it := uint64(0); it < iters; it++ {
		fmt.Printf("ITER %d %d %d\n", it, recNs[it], recChk[it])
	}
	fmt.Printf("DONE %d\n", lastChk)
}
