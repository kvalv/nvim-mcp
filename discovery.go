package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/neovim/go-client/nvim"
)

// discoverSocket finds the best neovim socket to connect to.
// Priority: $NVIM > $NVIM_LISTEN_ADDRESS > cwd match (with last-edit tiebreak).
func discoverSocket(targetCwd string) (string, error) {
	// Mode 1: embedded in neovim
	if addr := os.Getenv("NVIM"); addr != "" {
		return addr, nil
	}

	// Mode 2: explicit socket
	if addr := os.Getenv("NVIM_LISTEN_ADDRESS"); addr != "" {
		return addr, nil
	}

	// Mode 3: tmux sibling pane detection
	if os.Getenv("TMUX") != "" {
		sock, err := discoverViaTmux()
		if err == nil && sock != "" {
			return sock, nil
		}
		// Fall through to cwd match if tmux discovery fails
	}

	// Mode 4: discover by cwd match
	sockets, err := findNvimSockets()
	if err != nil {
		return "", fmt.Errorf("discover sockets: %w", err)
	}
	if len(sockets) == 0 {
		return "", fmt.Errorf("no neovim instances found")
	}

	type candidate struct {
		socket      string
		changedtick int
	}
	var candidates []candidate

	for _, sock := range sockets {
		v, err := nvim.Dial(sock)
		if err != nil {
			continue
		}
		var cwd string
		err = v.ExecLua("return vim.fn.getcwd()", &cwd)
		if err != nil {
			v.Close()
			continue
		}
		if cwd != targetCwd {
			v.Close()
			continue
		}
		// Get changedtick for tiebreaking
		var tick int
		err = v.ExecLua("return vim.api.nvim_buf_get_changedtick(0)", &tick)
		if err != nil {
			tick = 0
		}
		v.Close()
		candidates = append(candidates, candidate{socket: sock, changedtick: tick})
	}

	if len(candidates) == 0 {
		// No cwd match -- fall back to any socket if there's exactly one
		if len(sockets) == 1 {
			return sockets[0], nil
		}
		return "", fmt.Errorf("no neovim instance found matching cwd %s", targetCwd)
	}

	// Tiebreak: highest changedtick = most recently edited
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].changedtick > candidates[j].changedtick
	})
	return candidates[0].socket, nil
}

// findNvimSockets looks for neovim unix sockets in the runtime directory.
func findNvimSockets() ([]string, error) {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}

	// Neovim creates sockets like /run/user/1000/nvim.12345.0
	matches, err := filepath.Glob(filepath.Join(runtimeDir, "nvim.*"))
	if err != nil {
		return nil, err
	}

	var sockets []string
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil {
			continue
		}
		// Sockets show up as irregular files (not regular, not dir)
		if info.Mode().Type()&os.ModeSocket != 0 {
			sockets = append(sockets, m)
		}
	}
	return sockets, nil
}

// discoverViaTmux finds a neovim socket by looking at sibling tmux panes.
// It lists pane PIDs in the current window, walks their process trees to find
// nvim, then matches against known sockets via /proc/<pid>/fd/ symlinks.
func discoverViaTmux() (string, error) {
	// Get sibling pane PIDs (all panes in current window)
	out, err := exec.Command("tmux", "list-panes", "-F", "#{pane_pid}").Output()
	if err != nil {
		return "", fmt.Errorf("tmux list-panes: %w", err)
	}

	knownSockets, err := findNvimSockets()
	if err != nil {
		return "", err
	}
	if len(knownSockets) == 0 {
		return "", fmt.Errorf("no nvim sockets found")
	}
	socketSet := make(map[string]bool)
	for _, s := range knownSockets {
		socketSet[s] = true
	}

	myPid := os.Getpid()

	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pid, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			continue
		}
		// Find all nvim processes in this pane's process tree
		nvimPids := findNvimInTree(pid)
		for _, npid := range nvimPids {
			if npid == myPid {
				continue
			}
			sock := findSocketForPid(npid, socketSet)
			if sock != "" {
				return sock, nil
			}
		}
	}
	return "", fmt.Errorf("no nvim found in sibling tmux panes")
}

// findNvimInTree walks the process tree rooted at pid and returns PIDs of any
// nvim processes found.
func findNvimInTree(pid int) []int {
	var result []int
	// Check if this pid is nvim
	if isNvimProcess(pid) {
		result = append(result, pid)
	}
	// Walk children
	childrenPath := fmt.Sprintf("/proc/%d/task/%d/children", pid, pid)
	data, err := os.ReadFile(childrenPath)
	if err != nil {
		// Fallback: try pgrep
		out, err := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
		if err != nil {
			return result
		}
		data = out
	}
	for _, field := range strings.Fields(string(data)) {
		cpid, err := strconv.Atoi(field)
		if err != nil {
			continue
		}
		result = append(result, findNvimInTree(cpid)...)
	}
	return result
}

// isNvimProcess checks if a given PID is a neovim process by reading /proc/<pid>/comm.
func isNvimProcess(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return false
	}
	comm := strings.TrimSpace(string(data))
	return comm == "nvim"
}

// findSocketForPid looks at the file descriptors of a process to find a known
// neovim socket.
func findSocketForPid(pid int, knownSockets map[string]bool) string {
	fdDir := fmt.Sprintf("/proc/%d/fd", pid)
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(fdDir, entry.Name()))
		if err != nil {
			continue
		}
		if knownSockets[link] {
			return link
		}
	}
	return ""
}
