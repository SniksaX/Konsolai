package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// mcpPrivatePromptOut receives the private-server question (tests capture it).
var mcpPrivatePromptOut io.Writer = os.Stderr

// mcpPrivatePrompt asks once per process before a private MCP server's results
// reach a remote main model. The runtime remembers the answer; --yes skips the
// hook entirely, and a run that cannot read an answer refuses it without
// printing an unanswerable question.
func mcpPrivatePrompt(server string) (bool, error) {
	return confirmMCPPrivate(server, stdinIsTTY(), os.Stdin, mcpPrivatePromptOut)
}

// confirmMCPPrivate reads the y/n answer for one private MCP server. The prompt
// names the server only; no configured env value, header value or command line
// enters it. A non-interactive run refuses, and EOF or Ctrl+C count as n.
func confirmMCPPrivate(server string, tty bool, in io.Reader, out io.Writer) (bool, error) {
	if !tty {
		return false, nil
	}
	fmt.Fprintf(out, "this sends MCP results from %s to the remote model [y/N]: ", server)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && line == "" {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}
