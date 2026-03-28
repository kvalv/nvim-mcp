package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerTools(server *mcp.Server, client func() NvimClient) {
	emptySchema := json.RawMessage(`{"type":"object"}`)

	server.AddTool(&mcp.Tool{
		Name:        "get_current_buffer",
		Description: "Returns the current buffer's file path and contents",
		InputSchema: emptySchema,
	}, makeHandler(client, handleGetCurrentBuffer))

	server.AddTool(&mcp.Tool{
		Name:        "get_buffer_content",
		Description: "Get contents of a specific buffer by file path",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"File path of the buffer"}},"required":["path"]}`),
	}, makeHandler(client, handleGetBufferContent))

	server.AddTool(&mcp.Tool{
		Name:        "list_buffers",
		Description: "List all open buffers with metadata (path, modified, loaded)",
		InputSchema: emptySchema,
	}, makeHandler(client, handleListBuffers))

	server.AddTool(&mcp.Tool{
		Name:        "update_buffer",
		Description: "Replace buffer contents in neovim",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"File path of the buffer"},"content":{"type":"string","description":"New content for the buffer"}},"required":["path","content"]}`),
	}, makeHandler(client, handleUpdateBuffer))

	server.AddTool(&mcp.Tool{
		Name:        "open_file",
		Description: "Open a file in the neovim instance",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"File path to open"}},"required":["path"]}`),
	}, makeHandler(client, handleOpenFile))

	server.AddTool(&mcp.Tool{
		Name:        "reload_buffer",
		Description: "Reload a specific buffer from disk",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"File path of the buffer to reload"}},"required":["path"]}`),
	}, makeHandler(client, handleReloadBuffer))

	server.AddTool(&mcp.Tool{
		Name:        "reload_all_buffers",
		Description: "Reload all buffers from disk",
		InputSchema: emptySchema,
	}, makeHandler(client, handleReloadAllBuffers))

	server.AddTool(&mcp.Tool{
		Name:        "get_diagnostics",
		Description: "Get LSP diagnostics for a buffer (errors, warnings, hints). If no path given, uses current buffer.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"File path (optional, defaults to current buffer)"}}}`),
	}, makeHandler(client, handleGetDiagnostics))

	server.AddTool(&mcp.Tool{
		Name:        "execute_command",
		Description: "Run an ex command in neovim (e.g. :sort, :s/foo/bar/g)",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","description":"The ex command to run"}},"required":["command"]}`),
	}, makeHandler(client, handleExecuteCommand))

	server.AddTool(&mcp.Tool{
		Name:        "get_visible_windows",
		Description: "List all visible windows with buffer path, cursor position, and visible line range",
		InputSchema: emptySchema,
	}, makeHandler(client, handleGetVisibleWindows))

	server.AddTool(&mcp.Tool{
		Name:        "show_location",
		Description: "Show a file location in neovim. Can target an existing window or create a split. Optionally set cursor, viewport, and highlight lines.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"File path to open"},"window":{"type":"integer","description":"Target window ID (from get_visible_windows). If omitted and no split, uses current window."},"split":{"type":"string","enum":["left","right","above","below"],"description":"Create a new split instead of targeting existing window"},"line":{"type":"integer","description":"Cursor line (1-based)"},"col":{"type":"integer","description":"Cursor column (0-based)"},"topline":{"type":"integer","description":"Scroll so this line is at the top of the window (1-based)"},"highlight_from":{"type":"integer","description":"Start of line range to highlight (1-based)"},"highlight_to":{"type":"integer","description":"End of line range to highlight (1-based, defaults to highlight_from)"}}}`),
	}, makeHandler(client, handleShowLocation))
}

func registerResources(server *mcp.Server, client func() NvimClient) {
	server.AddResource(&mcp.Resource{
		URI:         "nvim://current-buffer",
		Name:        "current-buffer",
		Description: "Current buffer path and contents",
		MIMEType:    "text/plain",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		c := client()
		if c == nil {
			return nil, fmt.Errorf("no neovim connection")
		}
		path, content, err := c.CurrentBufferContent()
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("File: %s\n\n%s", path, content)
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{URI: "nvim://current-buffer", Text: text}},
		}, nil
	})

	server.AddResource(&mcp.Resource{
		URI:         "nvim://location",
		Name:        "location",
		Description: "Current cursor position (file, line, col)",
		MIMEType:    "text/plain",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		c := client()
		if c == nil {
			return nil, fmt.Errorf("no neovim connection")
		}
		file, line, col, err := c.CursorPosition()
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("%s:%d:%d", file, line, col)
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{URI: "nvim://location", Text: text}},
		}, nil
	})
}

type toolFunc func(context.Context, NvimClient, *mcp.CallToolRequest) (*mcp.CallToolResult, error)

func makeHandler(client func() NvimClient, fn toolFunc) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		c := client()
		if c == nil {
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "error: no neovim connection"}},
				IsError: true,
			}, nil
		}
		return fn(ctx, c, req)
	}
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

func getArg(req *mcp.CallToolRequest, key string) string {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
		return ""
	}
	raw, ok := args[key]
	if !ok {
		return ""
	}
	var val string
	if err := json.Unmarshal(raw, &val); err != nil {
		return ""
	}
	return val
}

func getIntArg(req *mcp.CallToolRequest, key string) int {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
		return 0
	}
	raw, ok := args[key]
	if !ok {
		return 0
	}
	var val int
	if err := json.Unmarshal(raw, &val); err != nil {
		return 0
	}
	return val
}

func handleGetCurrentBuffer(_ context.Context, c NvimClient, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path, content, err := c.CurrentBufferContent()
	if err != nil {
		return nil, err
	}
	return textResult(fmt.Sprintf("File: %s\n\n%s", path, content)), nil
}

func handleGetBufferContent(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path := getArg(req, "path")
	if path == "" {
		return textResult("error: path is required"), nil
	}
	content, err := c.BufferContent(path)
	if err != nil {
		return nil, err
	}
	return textResult(content), nil
}

func handleListBuffers(_ context.Context, c NvimClient, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	bufs, err := c.ListBuffers()
	if err != nil {
		return nil, err
	}
	var sb strings.Builder
	for _, b := range bufs {
		mod := ""
		if b.Modified {
			mod = " [modified]"
		}
		fmt.Fprintf(&sb, "%d: %s%s\n", b.BufNr, b.Path, mod)
	}
	if sb.Len() == 0 {
		return textResult("no buffers open"), nil
	}
	return textResult(sb.String()), nil
}

func handleUpdateBuffer(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path := getArg(req, "path")
	content := getArg(req, "content")
	if path == "" || content == "" {
		return textResult("error: path and content are required"), nil
	}
	if err := c.SetBufferContent(path, content); err != nil {
		return nil, err
	}
	return textResult("buffer updated"), nil
}

func handleOpenFile(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path := getArg(req, "path")
	if path == "" {
		return textResult("error: path is required"), nil
	}
	if err := c.OpenFile(path); err != nil {
		return nil, err
	}
	return textResult("opened " + path), nil
}

func handleReloadBuffer(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path := getArg(req, "path")
	if path == "" {
		return textResult("error: path is required"), nil
	}
	if err := c.ReloadBuffer(path); err != nil {
		return nil, err
	}
	return textResult("reloaded " + path), nil
}

func handleReloadAllBuffers(_ context.Context, c NvimClient, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := c.ReloadAllBuffers(); err != nil {
		return nil, err
	}
	return textResult("all buffers reloaded"), nil
}

func handleGetDiagnostics(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path := getArg(req, "path")
	diags, err := c.GetDiagnostics(path)
	if err != nil {
		return nil, err
	}
	if len(diags) == 0 {
		return textResult("no diagnostics"), nil
	}
	var sb strings.Builder
	severityNames := []string{"Error", "Warn", "Info", "Hint"}
	for _, d := range diags {
		sev := "Unknown"
		if d.Severity >= 1 && d.Severity <= 4 {
			sev = severityNames[d.Severity-1]
		}
		src := ""
		if d.Source != "" {
			src = fmt.Sprintf(" [%s]", d.Source)
		}
		fmt.Fprintf(&sb, "%d:%d %s%s: %s\n", d.Line+1, d.Col+1, sev, src, d.Message)
	}
	return textResult(sb.String()), nil
}

func handleExecuteCommand(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	cmd := getArg(req, "command")
	if cmd == "" {
		return textResult("error: command is required"), nil
	}
	output, err := c.ExecuteCommand(cmd)
	if err != nil {
		return nil, err
	}
	if output == "" {
		return textResult("command executed"), nil
	}
	return textResult(output), nil
}

func handleGetVisibleWindows(_ context.Context, c NvimClient, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	wins, err := c.VisibleWindows()
	if err != nil {
		return nil, err
	}
	var sb strings.Builder
	for _, w := range wins {
		fmt.Fprintf(&sb, "win %d: %s (line %d:%d, cursor %d:%d)\n", w.WinID, w.Path, w.TopLine, w.BotLine, w.Line, w.Col)
	}
	if sb.Len() == 0 {
		return textResult("no visible windows"), nil
	}
	return textResult(sb.String()), nil
}

func handleShowLocation(_ context.Context, c NvimClient, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	opts := ShowLocationOpts{
		Path:          getArg(req, "path"),
		Window:        getIntArg(req, "window"),
		Split:         getArg(req, "split"),
		Line:          getIntArg(req, "line"),
		Col:           getIntArg(req, "col"),
		TopLine:       getIntArg(req, "topline"),
		HighlightFrom: getIntArg(req, "highlight_from"),
		HighlightTo:   getIntArg(req, "highlight_to"),
	}
	if err := c.ShowLocation(opts); err != nil {
		return nil, err
	}
	msg := "done"
	if opts.Path != "" {
		msg = fmt.Sprintf("showing %s", opts.Path)
	}
	if opts.HighlightFrom > 0 {
		to := opts.HighlightTo
		if to == 0 {
			to = opts.HighlightFrom
		}
		msg += fmt.Sprintf(" (highlighted lines %d-%d)", opts.HighlightFrom, to)
	}
	return textResult(msg), nil
}
