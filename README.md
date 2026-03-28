# nvim-mcp

MCP server (stdio) that connects Claude Code to a running Neovim instance.
Written in Go. Linux only (uses `/proc` for process discovery).

## What it does

Exposes Neovim buffer state and editing commands as MCP tools so Claude Code
can read, write, navigate, and highlight buffers in your editor.

### Tools

- `get_current_buffer` / `get_buffer_content` / `list_buffers` -- read buffer state
- `update_buffer` -- replace buffer contents
- `open_file` -- open a file in neovim
- `reload_buffer` / `reload_all_buffers` -- reload from disk
- `get_diagnostics` -- LSP diagnostics (errors, warnings, etc.)
- `execute_command` -- run any ex command
- `get_visible_windows` -- list visible windows with buffer path, cursor, viewport range
- `show_location` -- open a file in a window or split, set cursor/viewport, highlight lines

### Resources

- `nvim://current-buffer` -- current buffer path + contents
- `nvim://location` -- cursor position (file:line:col)

## Neovim discovery

I typically run tmux with multiple tabs, each with its own neovim session. Claude
runs either inside a neovim terminal buffer or in a sibling tmux pane. Since
there are several neovim instances running simultaneously, the server needs to
figure out which one to talk to. It tries these heuristics in order:

1. `$NVIM` env var (set automatically when running inside a neovim terminal buffer)
2. `$NVIM_LISTEN_ADDRESS` env var (explicit override)
3. **Tmux sibling detection** -- walks sibling pane process trees via `/proc` to
   find nvim PIDs and match their fd symlinks against known sockets
4. **cwd matching** -- connects to all sockets in `$XDG_RUNTIME_DIR/nvim.*`,
   queries each for its working directory, picks the one matching ours

Tmux detection and `/proc` walking are Linux-specific and tailored to my setup
(Manjaro, tmux, neovim in sibling panes). The cwd fallback is more portable but
requires the neovim instance to share the same working directory.

## Credit

Inspired by [laktek's article on using Claude Code with Neovim](https://www.laktek.com/using-claude-code-with-neovim).

## Install

```
go build -o nvim-mcp .
claude mcp add --transport stdio nvim -- /path/to/nvim-mcp
```

## Testing

```
gotestsum ./...
```

Tests run headless neovim (`--headless --clean --embed`) -- no display needed.
Three layers: unit tests with fake client, integration tests against real neovim,
and end-to-end tests through the full MCP stack.
