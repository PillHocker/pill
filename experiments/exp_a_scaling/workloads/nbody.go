// experiments/exp_a_scaling/workloads/nbody.go: scaled softened N-body integration (base: 32 bodies, 2,500 steps)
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

func initBodies(px, py, vx, vy []float64, seed uint64) {
	for i := range px {
		px[i] = float64(i)*0.5 - 4.0
		py[i] = float64((uint64(i)*5+seed)&15)*0.25 - 2.0
		vx[i] = 0.0
		vy[i] = 0.0
	}
}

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

func energyChk(px, py []float64) uint64 {
	e := 0.0
	for i := range px {
		e = e + px[i]*px[i] + py[i]*py[i]
	}
	return uint64(int64(e * 100.0))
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
	n := int((32 * num) / den)
	px := make([]float64, n)
	py := make([]float64, n)
	vx := make([]float64, n)
	vy := make([]float64, n)
	initBodies(px, py, vx, vy, seed)
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		initBodies(px, py, vx, vy, seed)
		for s := 0; s < 2500; s++ {
			step(px, py, vx, vy, 0.001)
		}
		lastChk = energyChk(px, py)
	}

	for it := uint64(0); it < iters; it++ {
		initBodies(px, py, vx, vy, seed)
		t0 := time.Now()
		for s := 0; s < 2500; s++ {
			step(px, py, vx, vy, 0.001)
		}
		dt := time.Since(t0).Nanoseconds()
		chk := energyChk(px, py)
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
