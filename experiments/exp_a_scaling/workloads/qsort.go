// experiments/exp_a_scaling/workloads/qsort.go: scaled Hoare quicksort on i64 (base: 1,000,000 elems)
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

func initArray(a []int64, seed uint64) {
	var x uint64 = 88172645463325252 + seed
	for i := range a {
		x = (x*6364136 + 1013904223) & 1152921504606846975
		a[i] = int64(x)
	}
}

//go:noinline
func qs(a []int64, lo, hi int64) {
	if lo >= hi {
		return
	}
	p := a[(lo+hi)>>1]
	i, j := lo, hi
	for i <= j {
		for a[i] < p {
			i++
		}
		for a[j] > p {
			j--
		}
		if i <= j {
			a[i], a[j] = a[j], a[i]
			i++
			j--
		}
	}
	qs(a, lo, j)
	qs(a, i, hi)
}

func verifyAndChk(a []int64) uint64 {
	n := len(a)
	for i := 1; i < n; i++ {
		if a[i-1] > a[i] {
			os.Exit(99)
		}
	}
	return uint64(a[0]) ^
		(uint64(a[n/4]) << 1) ^
		(uint64(a[n/2]) << 2) ^
		(uint64(a[(3*n)/4]) << 3) ^
		uint64(a[n-1])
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
	n := int((1000000 * num) / den)
	a := make([]int64, n)
	initArray(a, seed)
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		initArray(a, seed)
		qs(a, 0, int64(n-1))
		lastChk = verifyAndChk(a)
	}

	for it := uint64(0); it < iters; it++ {
		initArray(a, seed)
		t0 := time.Now()
		qs(a, 0, int64(n-1))
		dt := time.Since(t0).Nanoseconds()
		chk := verifyAndChk(a)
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
