package tools

import (
	"context"
	"github.com/SniksaX/Konsolai/internal/config"
	"strings"
	"testing"
)

// TestFindToolListsTheExactCallableNames: every match is one "- name: text"
// line whose name is the exposed function name, with no server:tool alias that
// the model could call by mistake.
func TestFindToolListsTheExactCallableNames(t *testing.T) {
	bridge := billyBridge(config.MCPTrustAsk)
	exposed, hidden, _ := bridge.Catalog(context.Background())
	tool := bridge.FindToolFor(exposed, hidden...)
	act, _ := tool.Prepare(`{"query":"count items"}`)
	res, err := act.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "\n- billy__count_items: ") {
		t.Fatalf("the exact callable name is not listed as '- name: text':\n%s", res.Output)
	}
	if strings.Contains(res.Output, "billy:count_items") {
		t.Fatalf("the output offers a server:tool alias:\n%s", res.Output)
	}
}

// TestFindToolIsExhaustedAfterItsThirdSearch: the tool reports it has nothing
// left to offer once its three searches are used, and not before.
func TestFindToolIsExhaustedAfterItsThirdSearch(t *testing.T) {
	bridge := billyBridge(config.MCPTrustAsk)
	exposed, hidden, _ := bridge.Catalog(context.Background())
	tool := bridge.FindToolFor(exposed, hidden...)
	ex, ok := tool.(interface{ Exhausted() bool })
	if !ok {
		t.Fatal("the find tool does not report exhaustion")
	}
	for i, q := range []string{"count", "create", "list month"} {
		if ex.Exhausted() {
			t.Fatalf("exhausted before search %d", i+1)
		}
		act, _ := tool.Prepare(`{"query":"` + q + `"}`)
		if _, err := act.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if !ex.Exhausted() {
		t.Fatal("not exhausted after three searches")
	}
}
