// benchmarks/probes/base64.go
package main

import "os"

//go:noinline
func b64Encode(src, dst, tab []byte) int {
	n := len(src)
	i, o := 0, 0
	for i+2 < n {
		v := (uint32(src[i]) << 16) | (uint32(src[i+1]) << 8) | uint32(src[i+2])
		dst[o] = tab[(v>>18)&63]
		dst[o+1] = tab[(v>>12)&63]
		dst[o+2] = tab[(v>>6)&63]
		dst[o+3] = tab[v&63]
		i += 3
		o += 4
	}
	return o
}

//go:noinline
func b64Decode(src, dst, rev []byte) int {
	n := len(src)
	i, o := 0, 0
	for i+3 < n {
		v := (uint32(rev[src[i]]) << 18) | (uint32(rev[src[i+1]]) << 12) | (uint32(rev[src[i+2]]) << 6) | uint32(rev[src[i+3]])
		dst[o] = byte((v >> 16) & 255)
		dst[o+1] = byte((v >> 8) & 255)
		dst[o+2] = byte(v & 255)
		i += 4
		o += 3
	}
	return o
}

func main() {
	tab := []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/")
	rev := make([]byte, 256)
	for i := 0; i < 64; i++ {
		rev[tab[i]] = byte(i)
	}
	const n = 196608
	src := make([]byte, n)
	enc := make([]byte, n*2)
	dec := make([]byte, n)
	for i := 0; i < n; i++ {
		src[i] = byte((i*37 + 13) & 255)
	}
	var acc uint64 = 0
	for r := 0; r < 40; r++ {
		elen := b64Encode(src, enc, tab)
		dlen := b64Decode(enc[:elen], dec, rev)
		acc += uint64(enc[r&1023]) + uint64(dec[dlen-1])
	}
	for i := 0; i < n; i++ {
		if dec[i] != src[i] {
			os.Exit(1)
		}
	}
	os.Exit(int(acc % 251))
}
