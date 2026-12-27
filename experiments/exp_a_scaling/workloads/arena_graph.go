// experiments/exp_a_scaling/workloads/arena_graph.go: scaled pointer-chasing graph walk (base: 16,384 nodes, 10.24M hops)
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Node struct {
	val  int64
	next uint64
	alt  uint64
	gen  int64
}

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
func walkGraph(nodes []Node, starts int) int64 {
	n := uint64(len(nodes))
	var acc int64
	for round := uint64(0); round < 20; round++ {
		for s := 0; s < starts; s++ {
			cur := (uint64(s)*37 + round) % n
			for hop := 0; hop < 256; hop++ {
				v := nodes[cur].val
				acc += v
				if (v & 1) == 0 {
					cur = nodes[cur].next
				} else {
					cur = nodes[cur].alt
				}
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
	nU64 := (16384 * num) / den
	n := int(nU64)
	starts := int((2000 * num) / den)
	nodes := make([]Node, n)
	for i := 0; i < n; i++ {
		iu := uint64(i)
		nodes[i] = Node{
			val:  int64(i & 255),
			next: (iu*1103515245 + 12345 + seed) % nU64,
			alt:  (iu*214013 + 2531011 + seed) % nU64,
			gen:  int64(i),
		}
	}
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		acc := walkGraph(nodes, starts)
		Sink = acc
		lastChk = uint64(acc)
	}

	for it := uint64(0); it < iters; it++ {
		t0 := time.Now()
		acc := walkGraph(nodes, starts)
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
