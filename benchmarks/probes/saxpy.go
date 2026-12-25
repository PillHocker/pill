// benchmarks/probes/saxpy.go
package main

import "os"

//go:noinline
func saxpy(x, y []float64, k float64) {
	for i := range x {
		y[i] = y[i] + x[i]*k
	}
}

func main() {
	const n = 16384
	x := make([]float64, n)
	y := make([]float64, n)
	for i := 0; i < n; i++ {
		x[i] = float64(i & 7)
		y[i] = 1.0
	}
	for r := 0; r < 3000; r++ {
		saxpy(x, y, 0.5)
	}
	os.Exit(int(int64(y[5]) % 251))
}
