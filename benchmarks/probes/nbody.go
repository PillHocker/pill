// benchmarks/probes/nbody.go
package main

import "os"

//go:noinline
func step(px, py, vx, vy []float64, dt float64) {
	n := len(px)
	for i := 0; i < n; i++ {
		xi, yi := px[i], py[i]
		fx, fy := 0.0, 0.0
		for j := 0; j < n; j++ {
			if j != i {
				dx := px[j] - xi
				dy := py[j] - yi
				d2 := dx*dx + dy*dy + 0.01
				inv := 1.0 / (d2 * d2)
				fx = fx + dx*inv
				fy = fy + dy*inv
			}
		}
		vx[i] = vx[i] + fx*dt
		vy[i] = vy[i] + fy*dt
	}
	for i := 0; i < n; i++ {
		px[i] = px[i] + vx[i]*dt
		py[i] = py[i] + vy[i]*dt
	}
}

func main() {
	const n = 32
	px := make([]float64, n)
	py := make([]float64, n)
	vx := make([]float64, n)
	vy := make([]float64, n)
	for i := 0; i < n; i++ {
		px[i] = float64(i)*0.5 - 4.0
		py[i] = float64((i*5)&15)*0.25 - 2.0
	}
	for s := 0; s < 2500; s++ {
		step(px, py, vx, vy, 0.001)
	}
	e := 0.0
	for i := 0; i < n; i++ {
		e = e + px[i]*px[i] + py[i]*py[i]
	}
	os.Exit(int(int64(e*100.0) % 251))
}
