// benchmarks/probes/tokenize.go
package main

import "os"

//go:noinline
func tokenize(s []byte) int64 {
	n := len(s)
	i := 0
	var toks int64 = 0
	for i < n {
		c := s[i]
		if c == 32 || c == 9 || c == 10 || c == 13 {
			i++
		} else if (c >= 97 && c <= 122) || (c >= 65 && c <= 90) || c == 95 {
			var length int64 = 0
			for i < n {
				d := s[i]
				if (d >= 97 && d <= 122) || (d >= 65 && d <= 90) || (d >= 48 && d <= 57) || d == 95 {
					i++
					length++
				} else {
					break
				}
			}
			toks += length*3 + 1
		} else if c >= 48 && c <= 57 {
			var v int64 = 0
			for i < n && s[i] >= 48 && s[i] <= 57 {
				v = (v*10 + int64(s[i]-48)) & 1048575
				i++
			}
			toks += v + 2
		} else {
			i++
			toks += 5
		}
	}
	return toks
}

func main() {
	s := []byte("fn compute_total(count: i64, scale_factor: i64) -> i64 {\n    var acc: i64 = 12345\n    var i: i64 = 0\n    while i < count { acc = (acc * 31 + i * 17) ^ scale_factor; i += 1 }\n    return acc + 98765\n}\n")
	var acc int64 = 0
	for r := 0; r < 250000; r++ {
		acc += tokenize(s)
	}
	os.Exit(int(acc % 251))
}
