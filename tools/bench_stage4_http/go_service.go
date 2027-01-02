// tools/bench_stage4_http/go_service.go — Idiomatic Go net/http equivalent of pill_service.pill.
// Strictly binds 127.0.0.1 only. Prints PORT=<port> to stdout on startup.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

type kvReq struct {
	Key string `json:"key"`
	Val *int64 `json:"val"`
}

type kvResp struct {
	Val int64 `json:"val"`
}

type kvStore struct {
	mu    sync.RWMutex
	items map[string]int64
}

func main() {
	mode := flag.String("mode", "eventloop", "ignored in Go (net/http uses goroutines)")
	workers := flag.Int("workers", 1, "GOMAXPROCS")
	port := flag.Int("port", 0, "loopback TCP port (0 = ephemeral)")
	flag.Parse()

	if *workers < 1 {
		*workers = 1
	}
	runtime.GOMAXPROCS(*workers)

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	addr := ln.Addr().(*net.TCPAddr)
	fmt.Printf("PORT=%d\n", addr.Port)
	logger.Info("starting", "mode", *mode)

	store := &kvStore{items: make(map[string]int64)}
	stopCh := make(chan struct{})
	var stopOnce sync.Once

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /kv", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, err := io.ReadAll(io.LimitReader(r.Body, 65536+1))
		if err != nil || len(body) > 65536 {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"err":"too_large"}`))
			return
		}
		var req kvReq
		if err := json.Unmarshal(body, &req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"err":"bad_json"}`))
			return
		}
		if req.Key == "" || req.Val == nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"err":"invalid"}`))
			return
		}
		store.mu.Lock()
		store.items[req.Key] = *req.Val
		store.mu.Unlock()
		_, _ = w.Write([]byte(`{"saved":true}`))
	})
	mux.HandleFunc("GET /kv/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		key := strings.TrimPrefix(r.URL.Path, "/kv/")
		if key == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"err":"empty_key"}`))
			return
		}
		store.mu.RLock()
		val, ok := store.items[key]
		store.mu.RUnlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"err":"not_found"}`))
			return
		}
		b, _ := json.Marshal(kvResp{Val: val})
		_, _ = w.Write(b)
	})
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 65536+1))
		if err != nil || len(body) > 65536 {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	})
	mux.HandleFunc("POST /__shutdown", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stopping":true}`))
		stopOnce.Do(func() { close(stopCh) })
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16384,
	}

	go func() {
		<-stopCh
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger.Info("stopped", "mode", *mode)
}
