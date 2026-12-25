// benchmarks/probes/nqueens.go
package main

import "os"

func solve(all, cols, d1, d2 int64) int64 {
	if cols == all {
		return 1
	}
	free := all & ^(cols | d1 | d2)
	var c int64 = 0
	for free != 0 {
		bit := free & -free
		free ^= bit
		c += solve(all, cols|bit, (d1|bit)<<1, (d2|bit)>>1)
	}
	return c
}

func main() {
	os.Exit(int(solve(4095, 0, 0, 0) % 251))
}
