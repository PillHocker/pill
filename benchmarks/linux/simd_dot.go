// benchmarks/linux/simd_dot.go: 2,000 dot products of 16,384 i32 (Pill uses AVX2 intrinsics, the others plain loops)

package main

import "os"

func dotRound(xs []int32, ys []int32) int64 {
	var sum int32
	for i := range xs {
		sum += xs[i] * ys[i]
	}
	return int64(sum)
}

func main() {
	const n = 16384
	xs := make([]int32, n)
	ys := make([]int32, n)
	for i := 0; i < n; i++ {
		xs[i] = int32((i*3 + 1) & 31)
		ys[i] = int32((i*5 + 2) & 31)
	}
	var acc int64
	for r := 0; r < 2000; r++ {
		acc += dotRound(xs, ys)
	}
	os.Exit(int(acc % 251))
}
