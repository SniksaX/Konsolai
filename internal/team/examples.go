package team

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/tools"
)

// examplesText are good pages in words: how they are built, with their sizes and colours. A
// model that reads no pictures gets them too.
//
//go:embed examples.md
var examplesText string

// exampleKinds are the pages that they are about.
var exampleKinds = []string{"product", "docs", "dashboard", "shop", "tool", "story"}

// exampleRules make a worker begin with a good page and not with the usual one.
const exampleRules = `
Before the first page of a new design, read a good example with design_examples, unless the user gave pictures, a link or a style: then that is the example. Take what fits this page, not its colours and words as they are, and write in one line on top of the style file what you keep from it. A page in an existing design follows that design.`

// example is one of them, or "".
func example(kind string) string {
	_, rest, ok := strings.Cut("\n"+examplesText, "\n## "+kind+"\n")
	if !ok {
		return ""
	}
	one, _, _ := strings.Cut(rest, "\n## ")
	return strings.TrimSpace(one)
}

func examplesTool() tools.Tool {
	return ReadTool("design_examples", "How a good page of this kind is built, with its sizes, colours and what spoils it. Read it once before you design.",
		`{"type":"object","properties":{"kind":{"type":"string","enum":["`+strings.Join(exampleKinds, `","`)+`"],"description":"product: presents one product. docs: explains. dashboard: numbers and states. shop: sells things. tool: people do a task in it. story: a person, a place or an event."}},"required":["kind"],"additionalProperties":false}`,
		func(_ context.Context, a struct {
			Kind string `json:"kind"`
		}) (string, error) {
			if !slices.Contains(exampleKinds, a.Kind) {
				return "", fmt.Errorf("kind is one of %s", strings.Join(exampleKinds, ", "))
			}
			return example(a.Kind), nil
		})
}
