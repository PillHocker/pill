// benchmarks/probes/hashmap.go
package main

import "os"

func main() {
	const capN = 65536
	const mask uint64 = 65535
	keys := make([]uint64, capN)
	vals := make([]uint64, capN)
	var x uint64 = 0x9e3779b97f4a7c15
	for k := 0; k < 300000; k++ {
		x = x*6364136223846793005 + 1442695040888963407
		key := ((x >> 16) & 32767) + 1
		idx := int(((key * 11400714819323198485) >> 48) & mask)
		for keys[idx] != 0 && keys[idx] != key {
			idx = (idx + 1) & int(mask)
		}
		keys[idx] = key
		vals[idx] += (key & 255) + 1
	}
	var acc uint64 = 0
	for k := 0; k < 300000; k++ {
		x = x*6364136223846793005 + 1442695040888963407
		key := ((x >> 16) & 32767) + 1
		idx := int(((key * 11400714819323198485) >> 48) & mask)
		for keys[idx] != 0 && keys[idx] != key {
			idx = (idx + 1) & int(mask)
		}
		if keys[idx] == key {
			acc += vals[idx]
		}
	}
	os.Exit(int(acc % 251))
}
