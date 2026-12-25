// benchmarks/probes/strsearch.go
package main

import "os"

//go:noinline
func searchBMH(hay, pat []byte, skip []int) int64 {
	n, m := len(hay), len(pat)
	last := m - 1
	var count int64 = 0
	i := 0
	for i+m <= n {
		j := last
		for hay[i+j] == pat[j] {
			if j == 0 {
				count++
				break
			}
			j--
		}
		i += skip[hay[i+last]]
	}
	return count
}

func main() {
	const n = 1048576
	hay := make([]byte, n)
	for i := 0; i < n; i++ {
		hay[i] = byte(97 + ((i*7 + (i >> 5)) & 15))
	}
	pat := []byte("abcdefgh")
	m := len(pat)
	for i := 0; i+m < n; i += 257 {
		copy(hay[i:], pat)
	}
	skip := make([]int, 256)
	for i := 0; i < 256; i++ {
		skip[i] = m
	}
	for i := 0; i+1 < m; i++ {
		skip[pat[i]] = m - 1 - i
	}
	var acc int64 = 0
	for r := 0; r < 40; r++ {
		acc += searchBMH(hay, pat, skip)
	}
	os.Exit(int(acc % 251))
}
