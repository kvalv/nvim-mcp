package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeNvimClient implements NvimClient for layer 1 tests.
type fakeNvimClient struct {
	buffers     map[string]string // path -> content
	currentBuf  string
	cursorLine  int
	cursorCol   int
	diagnostics []Diagnostic
	cwd         string
	commands    []string // record of executed commands
}

func (f *fakeNvimClient) CurrentBufferContent() (string, string, error) {
	return f.currentBuf, f.buffers[f.currentBuf], nil
}

func (f *fakeNvimClient) BufferContent(path string) (string, error) {
	content, ok := f.buffers[path]
	if !ok {
		return "", fmt.Errorf("buffer not found: %s", path)
	}
	return content, nil
}

func (f *fakeNvimClient) ListBuffers() ([]BufferInfo, error) {
	var bufs []BufferInfo
	i := 1
	for path := range f.buffers {
		bufs = append(bufs, BufferInfo{Path: path, BufNr: i, Loaded: true})
		i++
	}
	return bufs, nil
}

func (f *fakeNvimClient) SetBufferContent(path string, content string) error {
	if _, ok := f.buffers[path]; !ok {
		return fmt.Errorf("buffer not found: %s", path)
	}
	f.buffers[path] = content
	return nil
}

func (f *fakeNvimClient) OpenFile(path string) error {
	f.buffers[path] = ""
	return nil
}

func (f *fakeNvimClient) ReloadBuffer(path string) error {
	if _, ok := f.buffers[path]; !ok {
		return fmt.Errorf("buffer not found: %s", path)
	}
	return nil
}

func (f *fakeNvimClient) ReloadAllBuffers() error { return nil }

func (f *fakeNvimClient) GetDiagnostics(_ string) ([]Diagnostic, error) {
	return f.diagnostics, nil
}

func (f *fakeNvimClient) ExecuteCommand(cmd string) (string, error) {
	f.commands = append(f.commands, cmd)
	return "", nil
}

func (f *fakeNvimClient) CursorPosition() (string, int, int, error) {
	return f.currentBuf, f.cursorLine, f.cursorCol, nil
}

func (f *fakeNvimClient) VisibleWindows() ([]WindowInfo, error) {
	return []WindowInfo{
		{WinID: 1000, Path: f.currentBuf, Line: f.cursorLine, Col: f.cursorCol, TopLine: 1, BotLine: 50},
	}, nil
}

func (f *fakeNvimClient) ShowLocation(opts ShowLocationOpts) error {
	if opts.Path != "" {
		f.currentBuf = opts.Path
		if _, ok := f.buffers[opts.Path]; !ok {
			f.buffers[opts.Path] = ""
		}
	}
	if opts.Line > 0 {
		f.cursorLine = opts.Line
		f.cursorCol = opts.Col
	}
	return nil
}

func (f *fakeNvimClient) Cwd() (string, error) { return f.cwd, nil }
func (f *fakeNvimClient) Close() error         { return nil }

func setupTestServer(t *testing.T, fake *fakeNvimClient) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil)
	getClient := func() NvimClient { return fake }
	registerTools(server, getClient)
	registerResources(server, getClient)

	st, ct := mcp.NewInMemoryTransports()
	_, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}

	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]string) *mcp.CallToolResult {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      name,
		Arguments: json.RawMessage(raw),
	})
	if err != nil {
		t.Fatalf("call tool %s: %v", name, err)
	}
	return result
}

func resultText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) == 0 {
		t.Fatal("no content in result")
	}
	tc, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected TextContent, got %T", result.Content[0])
	}
	return tc.Text
}

func TestListBuffers(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/a.go": "package main", "/tmp/b.go": "package b"},
		currentBuf: "/tmp/a.go",
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "list_buffers", nil)
	text := resultText(t, result)
	if text == "no buffers open" {
		t.Fatal("expected buffers, got none")
	}
	if !contains(text, "/tmp/a.go") || !contains(text, "/tmp/b.go") {
		t.Fatalf("expected both buffers in output, got: %s", text)
	}
}

func TestGetCurrentBuffer(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/main.go": "package main\n\nfunc main() {}"},
		currentBuf: "/tmp/main.go",
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "get_current_buffer", nil)
	text := resultText(t, result)
	if !contains(text, "/tmp/main.go") {
		t.Fatalf("expected file path in output, got: %s", text)
	}
	if !contains(text, "package main") {
		t.Fatalf("expected content in output, got: %s", text)
	}
}

func TestGetBufferContent(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/x.go": "hello world"},
		currentBuf: "/tmp/x.go",
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "get_buffer_content", map[string]string{"path": "/tmp/x.go"})
	text := resultText(t, result)
	if text != "hello world" {
		t.Fatalf("expected 'hello world', got: %s", text)
	}
}

func TestUpdateBuffer(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/x.go": "old content"},
		currentBuf: "/tmp/x.go",
	}
	cs := setupTestServer(t, fake)

	callTool(t, cs, "update_buffer", map[string]string{"path": "/tmp/x.go", "content": "new content"})

	if fake.buffers["/tmp/x.go"] != "new content" {
		t.Fatalf("buffer not updated, got: %s", fake.buffers["/tmp/x.go"])
	}
}

func TestOpenFile(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{},
		currentBuf: "",
	}
	cs := setupTestServer(t, fake)

	callTool(t, cs, "open_file", map[string]string{"path": "/tmp/new.go"})

	if _, ok := fake.buffers["/tmp/new.go"]; !ok {
		t.Fatal("file not opened")
	}
}

func TestExecuteCommand(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/x.go": "stuff"},
		currentBuf: "/tmp/x.go",
	}
	cs := setupTestServer(t, fake)

	callTool(t, cs, "execute_command", map[string]string{"command": "sort"})

	if len(fake.commands) != 1 || fake.commands[0] != "sort" {
		t.Fatalf("expected command 'sort', got: %v", fake.commands)
	}
}

func TestGetDiagnostics(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/x.go": "stuff"},
		currentBuf: "/tmp/x.go",
		diagnostics: []Diagnostic{
			{Line: 0, Col: 5, Severity: 1, Message: "undefined: foo", Source: "gopls"},
		},
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "get_diagnostics", nil)
	text := resultText(t, result)
	if !contains(text, "Error") || !contains(text, "undefined: foo") || !contains(text, "gopls") {
		t.Fatalf("unexpected diagnostics output: %s", text)
	}
}

func TestGetDiagnosticsEmpty(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:     map[string]string{"/tmp/x.go": "stuff"},
		currentBuf:  "/tmp/x.go",
		diagnostics: []Diagnostic{},
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "get_diagnostics", nil)
	text := resultText(t, result)
	if text != "no diagnostics" {
		t.Fatalf("expected 'no diagnostics', got: %s", text)
	}
}

func TestResourceCurrentBuffer(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/main.go": "package main"},
		currentBuf: "/tmp/main.go",
	}
	cs := setupTestServer(t, fake)

	result, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "nvim://current-buffer"})
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if len(result.Contents) == 0 {
		t.Fatal("no contents")
	}
	if !contains(result.Contents[0].Text, "package main") {
		t.Fatalf("expected content, got: %s", result.Contents[0].Text)
	}
}

func TestResourceLocation(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/main.go": "package main"},
		currentBuf: "/tmp/main.go",
		cursorLine: 10,
		cursorCol:  5,
	}
	cs := setupTestServer(t, fake)

	result, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "nvim://location"})
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if len(result.Contents) == 0 {
		t.Fatal("no contents")
	}
	if result.Contents[0].Text != "/tmp/main.go:10:5" {
		t.Fatalf("expected '/tmp/main.go:10:5', got: %s", result.Contents[0].Text)
	}
}

func TestGetVisibleWindows(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/main.go": "package main"},
		currentBuf: "/tmp/main.go",
		cursorLine: 5,
		cursorCol:  3,
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "get_visible_windows", nil)
	text := resultText(t, result)
	if !contains(text, "/tmp/main.go") {
		t.Fatalf("expected buffer path in output, got: %s", text)
	}
	if !contains(text, "win 1000") {
		t.Fatalf("expected window ID in output, got: %s", text)
	}
}

func TestShowLocation(t *testing.T) {
	fake := &fakeNvimClient{
		buffers:    map[string]string{"/tmp/main.go": "package main"},
		currentBuf: "/tmp/main.go",
	}
	cs := setupTestServer(t, fake)

	result := callTool(t, cs, "show_location", map[string]string{"path": "/tmp/other.go"})
	text := resultText(t, result)
	if !contains(text, "/tmp/other.go") {
		t.Fatalf("expected path in output, got: %s", text)
	}
	if fake.currentBuf != "/tmp/other.go" {
		t.Fatalf("expected current buf to change, got: %s", fake.currentBuf)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
