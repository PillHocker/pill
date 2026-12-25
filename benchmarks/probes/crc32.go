// benchmarks/probes/crc32.go
package main

import "os"

//go:noinline
func crc32Buf(tab []uint32, buf []byte, seed uint32) uint32 {
	c := seed ^ 0xFFFFFFFF
	for _, b := range buf {
		c = (c >> 8) ^ tab[(c^uint32(b))&255]
	}
	return c ^ 0xFFFFFFFF
}

func main() {
	tab := make([]uint32, 256)
	for i := uint32(0); i < 256; i++ {
		c := i
		for b := 0; b < 8; b++ {
			if (c & 1) != 0 {
				c = (c >> 1) ^ 0xEDB88320
			} else {
				c >>= 1
			}
		}
		tab[i] = c
	}
	const n = 1048576
	buf := make([]byte, n)
	for j := 0; j < n; j++ {
		buf[j] = byte((j*131 + 17) & 255)
	}
	var crc uint32 = 0
	for r := 0; r < 24; r++ {
		crc = crc32Buf(tab, buf, crc)
	}
	os.Exit(int(crc % 251))
}
