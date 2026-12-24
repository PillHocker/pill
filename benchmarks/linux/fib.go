// benchmarks/linux/fib.go: naive recursive fib(38)

package main

import "os"

func fib(n int64) int64 {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}
func main() { os.Exit(int(fib(38) % 251)) }
