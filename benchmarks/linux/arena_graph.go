// benchmarks/linux/arena_graph.go: 10,240,000 hops through a 16,384-node graph

package main

import "os"

type Node struct {
	val  int64
	next int
	alt  int
	gen  int64
}

func main() {
	const n = 16384
	const mask = n - 1
	nodes := make([]Node, n)
	for i := 0; i < n; i++ {
		nodes[i] = Node{
			val:  int64(i & 255),
			next: (i*1103515245 + 12345) & mask,
			alt:  (i*214013 + 2531011) & mask,
			gen:  int64(i),
		}
	}
	var acc int64
	for round := 0; round < 20; round++ {
		for s := 0; s < 2000; s++ {
			cur := (s*37 + round) & mask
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
	os.Exit(int(acc % 251))
}
