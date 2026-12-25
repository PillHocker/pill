// benchmarks/probes/bintree.go
package main

import "os"

type TreeNode struct {
	key   int64
	left  int32
	right int32
}

func treeSum(nodes []TreeNode, idx int32, depth int64) int64 {
	if idx < 0 {
		return 0
	}
	nd := nodes[idx]
	return nd.key*depth + treeSum(nodes, nd.left, depth+1) + treeSum(nodes, nd.right, depth+1)
}

func main() {
	const n = 120000
	nodes := make([]TreeNode, n)
	var x uint64 = 12345678901234567
	nodes[0] = TreeNode{500000, -1, -1}
	for count := int32(1); int(count) < n; count++ {
		x = x*6364136223846793005 + 1442695040888963407
		key := int64((x >> 20) & 1048575)
		nodes[count] = TreeNode{key, -1, -1}
		cur := int32(0)
		for {
			if key < nodes[cur].key {
				if nodes[cur].left < 0 {
					nodes[cur].left = count
					break
				}
				cur = nodes[cur].left
			} else {
				if nodes[cur].right < 0 {
					nodes[cur].right = count
					break
				}
				cur = nodes[cur].right
			}
		}
	}
	var acc uint64 = 0
	for r := 0; r < 4; r++ {
		acc += uint64(treeSum(nodes, 0, 1))
	}
	os.Exit(int(acc % 251))
}
