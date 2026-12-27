// experiments/exp_a_scaling/workloads/http_parse.go: scaled HTTP/1.1 request parser (base: 500,000 requests)
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

var Sink int64

func argU64(idx int, defv uint64) uint64 {
	if len(os.Args) <= idx {
		return defv
	}
	v, err := strconv.ParseUint(os.Args[idx], 10, 64)
	if err != nil {
		return defv
	}
	return v
}

//go:noinline
func parseHTTP(raw []byte) int64 {
	i := 0
	n := len(raw)
	var methodLen int64
	for i < n && raw[i] != ' ' {
		methodLen++
		i++
	}
	if i < n {
		i++
	}
	var pathLen int64
	for i < n && raw[i] != ' ' {
		pathLen++
		i++
	}
	if i < n {
		i++
	}
	for i+1 < n && !(raw[i] == '\r' && raw[i+1] == '\n') {
		i++
	}
	i += 2
	var headers, hbytes int64
	for i+1 < n {
		if raw[i] == '\r' && raw[i+1] == '\n' {
			break
		}
		headers++
		for i+1 < n && !(raw[i] == '\r' && raw[i+1] == '\n') {
			hbytes++
			i++
		}
		i += 2
	}
	return methodLen + pathLen + headers*17 + hbytes
}

func main() {
	num := argU64(1, 1)
	den := argU64(2, 1)
	warmup := argU64(3, 0)
	iters := argU64(4, 1)
	seed := argU64(5, 0)
	if den == 0 {
		os.Exit(2)
	}

	recN := iters
	if recN == 0 {
		recN = 1
	}
	recNs := make([]int64, recN)
	recChk := make([]uint64, recN)

	s0 := time.Now()
	req := []byte("GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n")
	if seed != 0 {
		req[len(req)-5] = byte('0' + (seed % 10))
	}
	nReqs := int64((500000 * num) / den)
	setupNs := time.Since(s0).Nanoseconds()

	var lastChk uint64
	for w := uint64(0); w < warmup; w++ {
		var acc int64
		for k := int64(0); k < nReqs; k++ {
			acc += parseHTTP(req)
		}
		Sink = acc
		lastChk = uint64(acc)
	}

	for it := uint64(0); it < iters; it++ {
		t0 := time.Now()
		var acc int64
		for k := int64(0); k < nReqs; k++ {
			acc += parseHTTP(req)
		}
		Sink = acc
		dt := time.Since(t0).Nanoseconds()
		recNs[it] = dt
		recChk[it] = uint64(acc)
		lastChk = uint64(acc)
	}

	fmt.Printf("SETUP_NS %d\n", setupNs)
	for it := uint64(0); it < iters; it++ {
		fmt.Printf("ITER %d %d %d\n", it, recNs[it], recChk[it])
	}
	fmt.Printf("DONE %d\n", lastChk)
}
