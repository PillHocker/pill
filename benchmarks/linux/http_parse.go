// benchmarks/linux/http_parse.go: parse one HTTP/1.1 request 500,000 times

package main

import "os"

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
	req := []byte("GET /api/v1/items?limit=50&offset=100 HTTP/1.1\r\nHost: api.example.com\r\nUser-Agent: pill-bench/0.1\r\nAccept: application/json\r\nConnection: keep-alive\r\nX-Request-Id: 9f8e7d6c5b4a3210\r\n\r\n")
	var acc int64
	for iter := 0; iter < 500000; iter++ {
		acc += parseHTTP(req)
	}
	os.Exit(int(acc % 251))
}
