// benchmarks/probes/qsort.go
package main

import "os"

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

func main() {
	const n int64 = 1000000
	a := make([]int64, n)
	var x uint64 = 88172645463325252
	for i := int64(0); i < n; i++ {
		x = (x*6364136 + 1013904223) & 1152921504606846975
		a[i] = int64(x)
	}
	qs(a, 0, n-1)
	for i := int64(1); i < n; i++ {
		if a[i-1] > a[i] {
			os.Exit(1)
		}
	}
	os.Exit(int((a[0] ^ a[n/2] ^ a[n-1]) & 127))
}
