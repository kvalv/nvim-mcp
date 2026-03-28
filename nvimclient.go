package main

import (
	"fmt"
	"strings"

	"github.com/neovim/go-client/nvim"
)

type BufferInfo struct {
	Path     string
	Modified bool
	Loaded   bool
	BufNr    int
}

type Diagnostic struct {
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity int    `json:"severity"`
	Message  string `json:"message"`
	Source   string `json:"source"`
}

type WindowInfo struct {
	WinID   int
	Path    string
	Line    int
	Col     int
	TopLine int
	BotLine int
}

type ShowLocationOpts struct {
	Path          string
	Window        int    // existing window ID, 0 = unset
	Split         string // "left", "right", "above", "below", "" = current window
	Line          int    // 1-based, 0 = don't move
	Col           int    // 0-based
	TopLine       int    // 1-based, 0 = don't set
	HighlightFrom int    // 1-based, 0 = no highlight
	HighlightTo   int    // 1-based, 0 = same as HighlightFrom
}

type NvimClient interface {
	CurrentBufferContent() (path string, content string, err error)
	BufferContent(path string) (string, error)
	ListBuffers() ([]BufferInfo, error)
	SetBufferContent(path string, content string) error
	OpenFile(path string) error
	ReloadBuffer(path string) error
	ReloadAllBuffers() error
	GetDiagnostics(path string) ([]Diagnostic, error)
	ExecuteCommand(cmd string) (string, error)
	CursorPosition() (file string, line int, col int, err error)
	VisibleWindows() ([]WindowInfo, error)
	ShowLocation(opts ShowLocationOpts) error
	Cwd() (string, error)
	Close() error
}

type realNvimClient struct {
	v *nvim.Nvim
}

func NewNvimClient(v *nvim.Nvim) NvimClient {
	return &realNvimClient{v: v}
}

func (c *realNvimClient) Close() error {
	return c.v.Close()
}

func (c *realNvimClient) Cwd() (string, error) {
	var cwd string
	err := c.v.ExecLua("return vim.fn.getcwd()", &cwd)
	return cwd, err
}

func (c *realNvimClient) CurrentBufferContent() (string, string, error) {
	buf, err := c.v.CurrentBuffer()
	if err != nil {
		return "", "", fmt.Errorf("get current buffer: %w", err)
	}
	name, err := c.v.BufferName(buf)
	if err != nil {
		return "", "", fmt.Errorf("get buffer name: %w", err)
	}
	lines, err := c.v.BufferLines(buf, 0, -1, false)
	if err != nil {
		return "", "", fmt.Errorf("get buffer lines: %w", err)
	}
	return name, joinLines(lines), nil
}

func (c *realNvimClient) BufferContent(path string) (string, error) {
	buf, err := c.findBuffer(path)
	if err != nil {
		return "", err
	}
	lines, err := c.v.BufferLines(buf, 0, -1, false)
	if err != nil {
		return "", fmt.Errorf("get buffer lines: %w", err)
	}
	return joinLines(lines), nil
}

func (c *realNvimClient) ListBuffers() ([]BufferInfo, error) {
	bufs, err := c.v.Buffers()
	if err != nil {
		return nil, fmt.Errorf("list buffers: %w", err)
	}
	var result []BufferInfo
	for _, buf := range bufs {
		name, err := c.v.BufferName(buf)
		if err != nil {
			continue
		}
		loaded, err := c.v.IsBufferLoaded(buf)
		if err != nil {
			continue
		}
		var modified bool
		err = c.v.ExecLua("return vim.api.nvim_buf_get_option(select(1, ...), 'modified')", &modified, int(buf))
		if err != nil {
			modified = false
		}
		result = append(result, BufferInfo{
			Path:     name,
			Modified: modified,
			Loaded:   loaded,
			BufNr:    int(buf),
		})
	}
	return result, nil
}

func (c *realNvimClient) SetBufferContent(path string, content string) error {
	buf, err := c.findBuffer(path)
	if err != nil {
		return err
	}
	return c.v.SetBufferLines(buf, 0, -1, false, splitLines(content))
}

func (c *realNvimClient) OpenFile(path string) error {
	return c.v.Command("edit " + path)
}

func (c *realNvimClient) ReloadBuffer(path string) error {
	buf, err := c.findBuffer(path)
	if err != nil {
		return err
	}
	return c.v.Command(fmt.Sprintf("buffer %d | e!", int(buf)))
}

func (c *realNvimClient) ReloadAllBuffers() error {
	return c.v.Command("bufdo e!")
}

func (c *realNvimClient) GetDiagnostics(path string) ([]Diagnostic, error) {
	// If path is empty, use current buffer (0), otherwise find the buffer
	bufArg := "0"
	if path != "" {
		buf, err := c.findBuffer(path)
		if err != nil {
			return nil, err
		}
		bufArg = fmt.Sprintf("%d", int(buf))
	}

	var raw []map[string]interface{}
	code := fmt.Sprintf(`return vim.diagnostic.get(%s)`, bufArg)
	err := c.v.ExecLua(code, &raw)
	if err != nil {
		return nil, fmt.Errorf("get diagnostics: %w", err)
	}

	var diags []Diagnostic
	for _, d := range raw {
		diags = append(diags, Diagnostic{
			Line:     toInt(d["lnum"]),
			Col:      toInt(d["col"]),
			Severity: toInt(d["severity"]),
			Message:  toStr(d["message"]),
			Source:   toStr(d["source"]),
		})
	}
	return diags, nil
}

func toInt(v interface{}) int {
	switch n := v.(type) {
	case int64:
		return int(n)
	case uint64:
		return int(n)
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func toStr(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func (c *realNvimClient) ExecuteCommand(cmd string) (string, error) {
	var output string
	err := c.v.ExecLua("return vim.api.nvim_exec2(select(1, ...), {output = true}).output", &output, cmd)
	if err != nil {
		return "", fmt.Errorf("execute command: %w", err)
	}
	return output, nil
}

func (c *realNvimClient) CursorPosition() (string, int, int, error) {
	win, err := c.v.CurrentWindow()
	if err != nil {
		return "", 0, 0, fmt.Errorf("get current window: %w", err)
	}
	pos, err := c.v.WindowCursor(win)
	if err != nil {
		return "", 0, 0, fmt.Errorf("get cursor: %w", err)
	}
	buf, err := c.v.CurrentBuffer()
	if err != nil {
		return "", 0, 0, fmt.Errorf("get current buffer: %w", err)
	}
	name, err := c.v.BufferName(buf)
	if err != nil {
		return "", 0, 0, fmt.Errorf("get buffer name: %w", err)
	}
	return name, pos[0], pos[1], nil
}

func (c *realNvimClient) findBuffer(path string) (nvim.Buffer, error) {
	bufs, err := c.v.Buffers()
	if err != nil {
		return 0, fmt.Errorf("list buffers: %w", err)
	}
	for _, buf := range bufs {
		name, err := c.v.BufferName(buf)
		if err != nil {
			continue
		}
		if name == path {
			return buf, nil
		}
	}
	return 0, fmt.Errorf("buffer not found: %s", path)
}

func joinLines(lines [][]byte) string {
	strs := make([]string, len(lines))
	for i, l := range lines {
		strs[i] = string(l)
	}
	return strings.Join(strs, "\n")
}

func splitLines(content string) [][]byte {
	parts := strings.Split(content, "\n")
	result := make([][]byte, len(parts))
	for i, p := range parts {
		result[i] = []byte(p)
	}
	return result
}

func (c *realNvimClient) VisibleWindows() ([]WindowInfo, error) {
	var raw []map[string]interface{}
	err := c.v.ExecLua(`
		local result = {}
		for _, win in ipairs(vim.api.nvim_list_wins()) do
			local buf = vim.api.nvim_win_get_buf(win)
			local name = vim.api.nvim_buf_get_name(buf)
			local cursor = vim.api.nvim_win_get_cursor(win)
			local info = vim.fn.getwininfo(win)[1]
			table.insert(result, {
				win = win,
				path = name,
				line = cursor[1],
				col = cursor[2],
				topline = info.topline,
				botline = info.botline,
			})
		end
		return result
	`, &raw)
	if err != nil {
		return nil, fmt.Errorf("get visible windows: %w", err)
	}
	var wins []WindowInfo
	for _, w := range raw {
		wins = append(wins, WindowInfo{
			WinID:   toInt(w["win"]),
			Path:    toStr(w["path"]),
			Line:    toInt(w["line"]),
			Col:     toInt(w["col"]),
			TopLine: toInt(w["topline"]),
			BotLine: toInt(w["botline"]),
		})
	}
	return wins, nil
}

func (c *realNvimClient) ShowLocation(opts ShowLocationOpts) error {
	lua := `
		local opts = select(1, ...)
		local win

		-- Get or create target window
		if opts.window > 0 then
			win = opts.window
		elseif opts.split ~= "" then
			local cmds = {left="aboveleft vsplit", right="belowright vsplit", above="aboveleft split", below="belowright split"}
			local cmd = cmds[opts.split]
			if not cmd then
				error("invalid split: " .. opts.split)
			end
			vim.cmd(cmd)
			win = vim.api.nvim_get_current_win()
		else
			win = vim.api.nvim_get_current_win()
		end

		-- Open file if specified
		if opts.path ~= "" then
			vim.api.nvim_win_call(win, function()
				vim.cmd("edit " .. vim.fn.fnameescape(opts.path))
			end)
		end

		-- Set cursor position
		if opts.line > 0 then
			vim.api.nvim_win_set_cursor(win, {opts.line, opts.col})
		end

		-- Set viewport top line
		if opts.topline > 0 then
			vim.api.nvim_win_call(win, function()
				vim.fn.winrestview({topline = opts.topline})
			end)
		end

		-- Highlight lines
		if opts.highlight_from > 0 then
			local buf = vim.api.nvim_win_get_buf(win)
			local ns = vim.api.nvim_create_namespace("nvim-mcp-highlight")
			-- Clear previous highlights across all buffers
			for _, b in ipairs(vim.api.nvim_list_bufs()) do
				vim.api.nvim_buf_clear_namespace(b, ns, 0, -1)
			end
			-- Create a subtle highlight group if it doesn't exist
			local ok = pcall(vim.api.nvim_get_hl_by_name, "NvimMcpHighlight", true)
			if not ok or vim.tbl_isempty(vim.api.nvim_get_hl(0, {name = "NvimMcpHighlight"})) then
				vim.api.nvim_set_hl(0, "NvimMcpHighlight", {bg = "#3a3a3a", default = true})
			end
			local hl_to = opts.highlight_to
			if hl_to == 0 then hl_to = opts.highlight_from end
			for i = opts.highlight_from - 1, hl_to - 1 do
				vim.api.nvim_buf_set_extmark(buf, ns, i, 0, {
					line_hl_group = "NvimMcpHighlight",
				})
			end

			-- Auto-clear: after 5s or on cursor move, whichever first
			local cleared = false
			local function clear()
				if cleared then return end
				cleared = true
				for _, b in ipairs(vim.api.nvim_list_bufs()) do
					pcall(vim.api.nvim_buf_clear_namespace, b, ns, 0, -1)
				end
			end
			vim.defer_fn(clear, 5000)
			local group = vim.api.nvim_create_augroup("nvim_mcp_hl_clear", {clear = true})
			vim.api.nvim_create_autocmd("CursorMoved", {
				group = group,
				buffer = buf,
				once = true,
				callback = clear,
			})
		end
	`

	return c.v.ExecLua(lua, nil, map[string]interface{}{
		"window":         opts.Window,
		"split":          opts.Split,
		"path":           opts.Path,
		"line":           opts.Line,
		"col":            opts.Col,
		"topline":        opts.TopLine,
		"highlight_from": opts.HighlightFrom,
		"highlight_to":   opts.HighlightTo,
	})
}
