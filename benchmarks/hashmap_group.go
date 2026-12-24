package main

import (
	"fmt"
	"time"
)

func main() {
	hm := make(map[int64]int64, 32768)
	t0 := time.Now()
	for r := int64(0); r < 20; r++ {
		for i := int64(0); i < 100000; i++ {
			k := (i*7919 + r*31) % 16384
			cur := hm[k]
			hm[k] = cur + 1
		}
	}
	us := time.Since(t0).Microseconds()
	var sum int64
	for k := int64(0); k < 16384; k++ {
		sum += hm[k]
	}
	fmt.Printf("%d %d\n", us, sum)
}
