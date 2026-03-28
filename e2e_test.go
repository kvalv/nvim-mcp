package main

import (
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neovim/go-client/nvim"
)

func setupE2E(t *testing.T) (*mcp.ClientSession, string) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()

	v, err := nvim.NewChildProcess(
		nvim.ChildProcessArgs("--clean", "--embed", "--headless"),
		nvim.ChildProcessContext(ctx),
	)
	if err != nil {
		t.Fatalf("start nvim: %v", err)
	}
	t.Cleanup(func() { v.Close() })

	client := NewNvimClient(v)

	server := mcp.NewServer(&mcp.Implementation{Name: "e2e-test", Version: "0.1.0"}, nil)
	getClient := func() NvimClient { return client }
	registerTools(server, getClient)
	registerResources(server, getClient)

	st, ct := mcp.NewInMemoryTransports()
	_, err = server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "e2e-client", Version: "0.1.0"}, nil)
	cs, err := mcpClient.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}

	return cs, dir
}

func e2eCallTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]string) string {
	t.Helper()
	result := callTool(t, cs, name, args)
	return resultText(t, result)
}

func TestE2EGetCurrentBuffer(t *testing.T) {
	cs, dir := setupE2E(t)
	f := filepath.Join(dir, "test.go")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": f})
	e2eCallTool(t, cs, "update_buffer", map[string]string{
		"path":    f,
		"content": "package main\n\nfunc hello() {}",
	})

	text := e2eCallTool(t, cs, "get_current_buffer", nil)
	if !contains(text, f) {
		t.Fatalf("expected path in output, got: %s", text)
	}
	if !contains(text, "func hello()") {
		t.Fatalf("expected content in output, got: %s", text)
	}
}

func TestE2EUpdateThenRead(t *testing.T) {
	cs, dir := setupE2E(t)
	f := filepath.Join(dir, "roundtrip.txt")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": f})
	e2eCallTool(t, cs, "update_buffer", map[string]string{
		"path":    f,
		"content": "line1\nline2\nline3",
	})

	text := e2eCallTool(t, cs, "get_buffer_content", map[string]string{"path": f})
	if text != "line1\nline2\nline3" {
		t.Fatalf("round-trip failed, got: %q", text)
	}
}

func TestE2EListBuffers(t *testing.T) {
	cs, dir := setupE2E(t)
	a := filepath.Join(dir, "a.go")
	b := filepath.Join(dir, "b.go")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": a})
	e2eCallTool(t, cs, "open_file", map[string]string{"path": b})

	text := e2eCallTool(t, cs, "list_buffers", nil)
	if !contains(text, a) || !contains(text, b) {
		t.Fatalf("expected both files in buffer list, got: %s", text)
	}
}

func TestE2EExecuteCommandSort(t *testing.T) {
	cs, dir := setupE2E(t)
	f := filepath.Join(dir, "sort.txt")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": f})
	e2eCallTool(t, cs, "update_buffer", map[string]string{
		"path":    f,
		"content": "cherry\napple\nbanana",
	})
	e2eCallTool(t, cs, "execute_command", map[string]string{"command": "sort"})

	text := e2eCallTool(t, cs, "get_buffer_content", map[string]string{"path": f})
	if text != "apple\nbanana\ncherry" {
		t.Fatalf("expected sorted, got: %q", text)
	}
}

func TestE2EDiagnostics(t *testing.T) {
	cs, dir := setupE2E(t)
	f := filepath.Join(dir, "diag.go")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": f})

	// Push fake diagnostics via execute_command
	e2eCallTool(t, cs, "execute_command", map[string]string{
		"command": `lua local ns = vim.api.nvim_create_namespace("e2e") vim.diagnostic.set(ns, 0, {{lnum=0, col=0, severity=vim.diagnostic.severity.ERROR, message="broken", source="e2e-test"}})`,
	})

	text := e2eCallTool(t, cs, "get_diagnostics", nil)
	if !contains(text, "Error") || !contains(text, "broken") {
		t.Fatalf("expected diagnostic output, got: %s", text)
	}
}

func TestE2EResourceCurrentBuffer(t *testing.T) {
	cs, dir := setupE2E(t)
	f := filepath.Join(dir, "res.go")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": f})
	e2eCallTool(t, cs, "update_buffer", map[string]string{
		"path":    f,
		"content": "package res",
	})

	result, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "nvim://current-buffer"})
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if len(result.Contents) == 0 {
		t.Fatal("no contents")
	}
	if !contains(result.Contents[0].Text, "package res") {
		t.Fatalf("expected content, got: %s", result.Contents[0].Text)
	}
}

func TestE2EResourceLocation(t *testing.T) {
	cs, dir := setupE2E(t)
	f := filepath.Join(dir, "loc.go")

	e2eCallTool(t, cs, "open_file", map[string]string{"path": f})
	e2eCallTool(t, cs, "update_buffer", map[string]string{
		"path":    f,
		"content": "aaa\nbbb\nccc",
	})
	// Move cursor to line 3, col 3 (1-based) -> becomes row=3, col=2 (0-based)
	e2eCallTool(t, cs, "execute_command", map[string]string{"command": "call cursor(3, 3)"})

	result, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "nvim://location"})
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if len(result.Contents) == 0 {
		t.Fatal("no contents")
	}
	text := result.Contents[0].Text
	expected := f + ":3:2"
	if !contains(text, expected) {
		t.Fatalf("expected location %s, got: %s", expected, text)
	}
}
