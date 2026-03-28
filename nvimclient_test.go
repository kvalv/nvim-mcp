package main

import (
	"testing"

	"github.com/neovim/go-client/nvim"
)

func newTestNvim(t *testing.T) *nvim.Nvim {
	t.Helper()
	v, err := nvim.NewChildProcess(
		nvim.ChildProcessArgs("--clean", "--embed", "--headless"),
		nvim.ChildProcessContext(t.Context()),
	)
	if err != nil {
		t.Fatalf("start nvim: %v", err)
	}
	t.Cleanup(func() { v.Close() })
	return v
}

func TestRealCurrentBufferContent(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	// Open a buffer and set some content
	v.Command("edit /tmp/test-nvim-mcp.go")
	buf, _ := v.CurrentBuffer()
	v.SetBufferLines(buf, 0, -1, false, [][]byte{
		[]byte("package main"),
		[]byte(""),
		[]byte("func main() {}"),
	})

	path, content, err := c.CurrentBufferContent()
	if err != nil {
		t.Fatalf("CurrentBufferContent: %v", err)
	}
	if path != "/tmp/test-nvim-mcp.go" {
		t.Fatalf("expected path /tmp/test-nvim-mcp.go, got: %s", path)
	}
	if content != "package main\n\nfunc main() {}" {
		t.Fatalf("unexpected content: %q", content)
	}
}

func TestRealBufferContent(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/a.txt")
	buf, _ := v.CurrentBuffer()
	v.SetBufferLines(buf, 0, -1, false, [][]byte{[]byte("hello"), []byte("world")})

	content, err := c.BufferContent("/tmp/a.txt")
	if err != nil {
		t.Fatalf("BufferContent: %v", err)
	}
	if content != "hello\nworld" {
		t.Fatalf("unexpected content: %q", content)
	}
}

func TestRealBufferContentNotFound(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	_, err := c.BufferContent("/tmp/does-not-exist.txt")
	if err == nil {
		t.Fatal("expected error for missing buffer")
	}
}

func TestRealListBuffers(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/one.go")
	v.Command("edit /tmp/two.go")

	bufs, err := c.ListBuffers()
	if err != nil {
		t.Fatalf("ListBuffers: %v", err)
	}

	paths := make(map[string]bool)
	for _, b := range bufs {
		paths[b.Path] = true
	}
	if !paths["/tmp/one.go"] || !paths["/tmp/two.go"] {
		t.Fatalf("expected both buffers, got: %v", bufs)
	}
}

func TestRealSetBufferContent(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/edit.txt")
	buf, _ := v.CurrentBuffer()
	v.SetBufferLines(buf, 0, -1, false, [][]byte{[]byte("original")})

	err := c.SetBufferContent("/tmp/edit.txt", "replaced\ncontent")
	if err != nil {
		t.Fatalf("SetBufferContent: %v", err)
	}

	content, err := c.BufferContent("/tmp/edit.txt")
	if err != nil {
		t.Fatalf("BufferContent after set: %v", err)
	}
	if content != "replaced\ncontent" {
		t.Fatalf("unexpected content after set: %q", content)
	}
}

func TestRealOpenFile(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	// Use a temp dir to avoid swap file collisions
	dir := t.TempDir()
	path := dir + "/opened.go"

	err := c.OpenFile(path)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}

	bufs, err := c.ListBuffers()
	if err != nil {
		t.Fatalf("ListBuffers: %v", err)
	}
	found := false
	for _, b := range bufs {
		if b.Path == path {
			found = true
		}
	}
	if !found {
		t.Fatalf("opened file not in buffer list: %v", bufs)
	}
}

func TestRealCursorPosition(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/cursor.go")
	buf, _ := v.CurrentBuffer()
	v.SetBufferLines(buf, 0, -1, false, [][]byte{
		[]byte("line one"),
		[]byte("line two"),
		[]byte("line three"),
	})
	win, _ := v.CurrentWindow()
	v.SetWindowCursor(win, [2]int{2, 3}) // row 2 (1-based), col 3 (0-based)

	file, line, col, err := c.CursorPosition()
	if err != nil {
		t.Fatalf("CursorPosition: %v", err)
	}
	if file != "/tmp/cursor.go" {
		t.Fatalf("expected /tmp/cursor.go, got: %s", file)
	}
	if line != 2 || col != 3 {
		t.Fatalf("expected 2:3, got %d:%d", line, col)
	}
}

func TestRealExecuteCommand(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/exec.txt")
	buf, _ := v.CurrentBuffer()
	v.SetBufferLines(buf, 0, -1, false, [][]byte{
		[]byte("cherry"),
		[]byte("apple"),
		[]byte("banana"),
	})

	_, err := c.ExecuteCommand("sort")
	if err != nil {
		t.Fatalf("ExecuteCommand: %v", err)
	}

	content, _ := c.BufferContent("/tmp/exec.txt")
	if content != "apple\nbanana\ncherry" {
		t.Fatalf("expected sorted content, got: %q", content)
	}
}

func TestRealGetDiagnosticsEmpty(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/nodiag.go")

	diags, err := c.GetDiagnostics("")
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got: %v", diags)
	}
}

func TestRealGetDiagnosticsWithFake(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/diag.go")

	// Push fake diagnostics via vim.diagnostic.set()
	err := v.ExecLua(`
		local ns = vim.api.nvim_create_namespace("test")
		vim.diagnostic.set(ns, 0, {
			{lnum = 0, col = 5, severity = vim.diagnostic.severity.ERROR, message = "test error", source = "test"},
			{lnum = 2, col = 0, severity = vim.diagnostic.severity.WARN, message = "test warning", source = "test"},
		})
	`, nil)
	if err != nil {
		t.Fatalf("set diagnostics: %v", err)
	}

	diags, err := c.GetDiagnostics("")
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}
	if len(diags) != 2 {
		t.Fatalf("expected 2 diagnostics, got %d: %v", len(diags), diags)
	}

	cases := []struct {
		desc     string
		diag     Diagnostic
		wantSev  int
		wantMsg  string
		wantLine int
	}{
		{"error", diags[0], 1, "test error", 0},
		{"warning", diags[1], 2, "test warning", 2},
	}
	for _, tc := range cases {
		if tc.diag.Severity != tc.wantSev {
			t.Errorf("%s: expected severity %d, got %d", tc.desc, tc.wantSev, tc.diag.Severity)
		}
		if tc.diag.Message != tc.wantMsg {
			t.Errorf("%s: expected message %q, got %q", tc.desc, tc.wantMsg, tc.diag.Message)
		}
		if tc.diag.Line != tc.wantLine {
			t.Errorf("%s: expected line %d, got %d", tc.desc, tc.wantLine, tc.diag.Line)
		}
	}
}

func TestRealCwd(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	cwd, err := c.Cwd()
	if err != nil {
		t.Fatalf("Cwd: %v", err)
	}
	if cwd == "" {
		t.Fatal("cwd is empty")
	}
}

func TestRealVisibleWindows(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/visible.go")
	buf, _ := v.CurrentBuffer()
	v.SetBufferLines(buf, 0, -1, false, [][]byte{
		[]byte("line1"), []byte("line2"), []byte("line3"),
	})

	wins, err := c.VisibleWindows()
	if err != nil {
		t.Fatalf("VisibleWindows: %v", err)
	}
	if len(wins) != 1 {
		t.Fatalf("expected 1 window, got %d", len(wins))
	}
	if wins[0].Path != "/tmp/visible.go" {
		t.Fatalf("expected /tmp/visible.go, got: %s", wins[0].Path)
	}
	if wins[0].TopLine != 1 {
		t.Fatalf("expected topline 1, got: %d", wins[0].TopLine)
	}
}

func TestRealShowLocationSplit(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	dir := t.TempDir()
	f1 := dir + "/a.go"
	f2 := dir + "/b.go"

	v.Command("edit " + f1)

	err := c.ShowLocation(ShowLocationOpts{
		Path:  f2,
		Split: "right",
		Line:  1,
	})
	if err != nil {
		t.Fatalf("ShowLocation: %v", err)
	}

	wins, err := c.VisibleWindows()
	if err != nil {
		t.Fatalf("VisibleWindows: %v", err)
	}
	if len(wins) != 2 {
		t.Fatalf("expected 2 windows after split, got %d", len(wins))
	}

	paths := make(map[string]bool)
	for _, w := range wins {
		paths[w.Path] = true
	}
	if !paths[f1] || !paths[f2] {
		t.Fatalf("expected both files in windows, got: %v", wins)
	}
}

func TestRealShowLocationCursor(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/nav.go")
	buf, _ := v.CurrentBuffer()
	lines := make([][]byte, 20)
	for i := range lines {
		lines[i] = []byte("line content")
	}
	v.SetBufferLines(buf, 0, -1, false, lines)

	err := c.ShowLocation(ShowLocationOpts{
		Line: 10,
		Col:  3,
	})
	if err != nil {
		t.Fatalf("ShowLocation: %v", err)
	}

	_, line, col, err := c.CursorPosition()
	if err != nil {
		t.Fatalf("CursorPosition: %v", err)
	}
	if line != 10 || col != 3 {
		t.Fatalf("expected cursor at 10:3, got %d:%d", line, col)
	}
}

func TestRealShowLocationHighlight(t *testing.T) {
	v := newTestNvim(t)
	c := NewNvimClient(v)

	v.Command("edit /tmp/hl.go")
	buf, _ := v.CurrentBuffer()
	lines := make([][]byte, 10)
	for i := range lines {
		lines[i] = []byte("content")
	}
	v.SetBufferLines(buf, 0, -1, false, lines)

	err := c.ShowLocation(ShowLocationOpts{
		HighlightFrom: 3,
		HighlightTo:   5,
	})
	if err != nil {
		t.Fatalf("ShowLocation: %v", err)
	}

	// Verify extmarks exist in the namespace
	var count int
	err = v.ExecLua(`
		local ns = vim.api.nvim_create_namespace("nvim-mcp-highlight")
		local marks = vim.api.nvim_buf_get_extmarks(0, ns, 0, -1, {})
		return #marks
	`, &count)
	if err != nil {
		t.Fatalf("check extmarks: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected 3 highlighted lines (3-5), got %d extmarks", count)
	}
}
