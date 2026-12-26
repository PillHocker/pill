package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func lspFrame(v any) []byte {
	body, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body))
}

func lspReadAllMessages(r io.Reader) ([]map[string]any, error) {
	br := bufio.NewReader(r)
	var out []map[string]any
	for {
		contentLen := -1
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				if err == io.EOF && contentLen < 0 {
					return out, nil
				}
				return out, err
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				n, err := strconv.Atoi(strings.TrimSpace(line[len("content-length:"):]))
				if err != nil {
					return out, err
				}
				contentLen = n
			}
		}
		if contentLen <= 0 {
			continue
		}
		buf := make([]byte, contentLen)
		if _, err := io.ReadFull(br, buf); err != nil {
			return out, err
		}
		var m map[string]any
		if err := json.Unmarshal(buf, &m); err != nil {
			return out, fmt.Errorf("invalid JSON %q: %w", string(buf), err)
		}
		out = append(out, m)
	}
}

func TestLspHoverDefinitionAndDocumentSymbol(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	uri := "file:///" + strings.ReplaceAll(filepath.Join(dir, "sample.pill"), "\\", "/")

	src := strings.Join([]string{
		"struct Point { x: i64, y: i64 }",
		"fn add_pair(a: i64, b: i64) -> i64 {",
		"    let total: i64 = a + b",
		"    return total",
		"}",
		"fn main() -> i32 {",
		"    let r = add_pair(3, 4)",
		"    return i32(r)",
		"}",
	}, "\n") + "\n"

	var input bytes.Buffer
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}}))
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": uri, "languageId": "pill", "version": 1, "text": src},
		},
	}))
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "textDocument/documentSymbol",
		"params": map[string]any{"textDocument": map[string]any{"uri": uri}},
	}))
	// Hover on `add_pair` call at line 6, character 14
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "textDocument/hover",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": 6, "character": 14},
		},
	}))
	// Go-to-definition on `add_pair` call at line 6, character 14 -> should jump to line 1
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "textDocument/definition",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": 6, "character": 14},
		},
	}))
	// Go-to-definition on local `total` at line 3, character 12 -> should jump to line 2
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "textDocument/definition",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": 3, "character": 12},
		},
	}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "shutdown", "params": nil}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "method": "exit", "params": nil}))

	cmd := exec.Command(pillc, "lsp")
	cmd.Stdin = &input
	outBytes, err := cmd.Output()
	if err != nil {
		t.Fatalf("pillc lsp failed: %v", err)
	}

	msgs, err := lspReadAllMessages(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("failed to parse LSP output: %v\nraw:\n%s", err, string(outBytes))
	}

	byID := map[int]map[string]any{}
	for _, m := range msgs {
		if idf, ok := m["id"].(float64); ok {
			byID[int(idf)] = m
		}
	}

	// 1. Capabilities check
	initRes, ok := byID[1]["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing initialize result: %+v", byID[1])
	}
	caps := initRes["capabilities"].(map[string]any)
	for _, capName := range []string{"hoverProvider", "definitionProvider", "documentSymbolProvider"} {
		if caps[capName] != true {
			t.Fatalf("expected capability %s=true, got %+v", capName, caps)
		}
	}

	// 2. documentSymbol check: Point (23), add_pair (12), main (12)
	syms, ok := byID[2]["result"].([]any)
	if !ok || len(syms) != 3 {
		t.Fatalf("expected 3 document symbols, got: %+v", byID[2])
	}
	wantNames := []string{"Point", "add_pair", "main"}
	for i, w := range wantNames {
		sm := syms[i].(map[string]any)
		if sm["name"] != w {
			t.Fatalf("symbol %d: want %q, got %+v", i, w, sm)
		}
	}

	// 3. hover check: should include `fn add_pair(a: i64, b: i64) -> i64`
	hoverRes, ok := byID[3]["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing hover result: %+v", byID[3])
	}
	contents := hoverRes["contents"].(map[string]any)
	val, _ := contents["value"].(string)
	if !strings.Contains(val, "fn add_pair(a: i64, b: i64) -> i64") {
		t.Fatalf("unexpected hover content: %q", val)
	}

	// 4. definition check on `add_pair` -> line 1
	defFn, ok := byID[4]["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing definition result for add_pair: %+v", byID[4])
	}
	defRange := defFn["range"].(map[string]any)
	defStart := defRange["start"].(map[string]any)
	if int(defStart["line"].(float64)) != 1 {
		t.Fatalf("expected add_pair definition on line 1, got %+v", defFn)
	}

	// 5. definition check on local `total` -> line 2
	defLoc, ok := byID[5]["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing definition result for total: %+v", byID[5])
	}
	locStart := defLoc["range"].(map[string]any)["start"].(map[string]any)
	if int(locStart["line"].(float64)) != 2 {
		t.Fatalf("expected total definition on line 2, got %+v", defLoc)
	}
}
