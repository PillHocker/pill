// benchmarks/probes/structs.go
package main

import "os"

type V3 struct{ x, y, z uint64 }

func add(a, b V3) V3 { return V3{a.x + b.x, a.y + b.y, a.z + b.z} }
func cross(a, b V3) V3 {
	return V3{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x}
}

func main() {
	p := V3{1, 2, 3}
	q := V3{3, 2, 2}
	for i := 0; i < 10000000; i++ {
		p = add(cross(p, q), q)
	}
	os.Exit(int((p.x ^ (p.y * 3) ^ (p.z * 5)) & 127))
}
