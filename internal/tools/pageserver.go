package tools

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// onlyPages reports a folder that a plain file server can show: it has a page and no
// package.json, which says itself how to start.
func onlyPages(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		return false
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if name := strings.ToLower(e.Name()); e.Type().IsRegular() && (strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".htm")) {
			return true
		}
	}
	return false
}

// pageServer is the command that shows the pages of a folder on this machine only, with
// a program that is there. ok is false without one.
func pageServer() (command string, port int, ok bool) {
	forms := []struct{ program, command string }{
		{"python3", "python3 -m http.server %d --bind 127.0.0.1"},
		{"php", "php -S 127.0.0.1:%d"},
		{"busybox", "busybox httpd -f -p 127.0.0.1:%d"},
	}
	for _, f := range forms {
		if _, err := exec.LookPath(f.program); err != nil {
			continue
		}
		for port = 8000; port < 8100; port++ {
			if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
				_ = l.Close()
				return fmt.Sprintf(f.command, port), port, true
			}
		}
		return "", 0, false
	}
	return "", 0, false
}
