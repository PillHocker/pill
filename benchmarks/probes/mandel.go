// benchmarks/probes/mandel.go
package main

import "os"

func iters(cr, ci float64) int64 {
	zr, zi := 0.0, 0.0
	for n := int64(0); n < 200; n++ {
		r2 := zr * zr
		i2 := zi * zi
		if r2+i2 > 4.0 {
			return n
		}
		zi = 2.0*zr*zi + ci
		zr = r2 - i2 + cr
	}
	return 200
}

func main() {
	var t int64 = 0
	for y := int64(0); y < 400; y++ {
		for x := int64(0); x < 400; x++ {
			t += iters(float64(x)*0.0075-2.0, float64(y)*0.0075-1.5)
		}
	}
	os.Exit(int(t % 251))
}
