// benchmarks/linux/mat_loop.go: 200 x 256 x 256 integer multiply-accumulate

package main

import "os"

func main() {
	var acc int64
	for r := int64(0); r < 200; r++ {
		for i := int64(0); i < 256; i++ {
			for j := int64(0); j < 256; j++ {
				a := (i*3 + r) & 127
				b := (j*5 + r) & 127
				acc += a*b + (a ^ b)
			}
		}
	}
	os.Exit(int(acc % 251))
}
