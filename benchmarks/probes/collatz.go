// benchmarks/probes/collatz.go
package main

import "os"

func main() {
	var best int64 = 0
	for n := int64(1); n < 300000; n++ {
		x := n
		var s int64 = 0
		for x != 1 {
			if (x & 1) == 0 {
				x = x / 2
			} else {
				x = x*3 + 1
			}
			s++
		}
		if s > best {
			best = s
		}
	}
	os.Exit(int(best % 251))
}
