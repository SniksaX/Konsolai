package team

import (
	"encoding/json"
	"regexp"

	"github.com/SniksaX/Konsolai/internal/tools"
)

// maxTry is the longest time of a command that tries a page, in seconds. Such a command often
// waits for something that never comes, like a browser that is not there.
const maxTry = 120

// pageTry finds a browser, a tool that drives one, or a server that runs until it is stopped.
var pageTry = regexp.MustCompile(`(?i)\b(chromium|google-chrome|chrome|firefox|playwright|puppeteer|selenium|http\.server|(npm|pnpm|yarn)\s+(run\s+)?(dev|start|serve|preview)|npx\s+(vite|serve|http-server))\b`)

// shortTry is run_shell with that limit.
type shortTry struct{ tools.Tool }

func (s shortTry) Prepare(raw string) (tools.Action, error) { return s.Tool.Prepare(shorten(raw)) }

func shorten(raw string) string {
	var args map[string]any
	if json.Unmarshal([]byte(raw), &args) != nil {
		return raw // the tool says what is wrong with it
	}
	cmd, _ := args["cmd"].(string)
	command, _ := args["command"].(string)
	if sec, ok := args["timeout_sec"].(float64); !ok || sec <= maxTry || !pageTry.MatchString(cmd+" "+command) {
		return raw
	}
	args["timeout_sec"] = maxTry
	short, err := json.Marshal(args)
	if err != nil {
		return raw
	}
	return string(short)
}
