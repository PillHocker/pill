// benchmarks/probes/matmul.go
package main

import "os"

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

func main() {
	const n = 128
	a := make([]float64, n*n)
	b := make([]float64, n*n)
	c := make([]float64, n*n)
	for i := 0; i < n*n; i++ {
		a[i] = float64((i*7+3)&31) * 0.125
		b[i] = float64((i*11+5)&31) * 0.125
	}
	for r := 0; r < 4; r++ {
		matmul(a, b, c, n)
	}
	sum := 0.0
	for i := 0; i < n*n; i++ {
		sum = sum + c[i]
	}
	os.Exit(int(int64(sum) % 251))
}
