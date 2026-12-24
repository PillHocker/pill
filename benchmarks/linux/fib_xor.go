// benchmarks/linux/fib_xor.go: fib(38) with one extra xor; checks that a fib win is not one matched code shape

package main

import "os"

func fib(n int64) int64 {
	if n < 2 {
		return n
	}
	return (fib(n-1) ^ 1) + fib(n-2)
}
func main() { os.Exit(int(fib(38) % 251)) }
