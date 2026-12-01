package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/web"
)

// sessionDetailJSON is the bounded session detail contract.
type sessionDetailJSON struct {
	ID      string `json:"id"`
	HasMore bool   `json:"has_more"`
	// NextCursor is null on the last page.
	NextCursor *string `json:"next_cursor"`
	Messages   []struct {
		Seq              int    `json:"seq"`
		Role             string `json:"role"`
		Content          string `json:"content"`
		ContentTruncated bool   `json:"content_truncated"`
		ContentBytes     int    `json:"content_bytes"`
	} `json:"messages"`
	Actions []struct {
		Seq             int    `json:"seq"`
		Output          string `json:"output"`
		OutputTruncated bool   `json:"output_truncated"`
		OutputBytes     int    `json:"output_bytes"`
	} `json:"actions"`
	FileChanges []struct {
		Path          string `json:"path"`
		Diff          string `json:"diff"`
		DiffTruncated bool   `json:"diff_truncated"`
		DiffBytes     int    `json:"diff_bytes"`
	} `json:"file_changes"`
}

// startPagingServer builds the real handler over one session service.
func startPagingServer(t *testing.T, svc session.Service) (*web.Server, *http.Client, string) {
	t.Helper()
	srv, err := web.New(web.Options{Sessions: svc, CWD: t.TempDir(), Profile: "p", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	return srv, approvalExchange(t, srv, h.URL), h.URL
}

// getSessionDetail GETs one detail page (query may include ?limit=&before=).
func getSessionDetail(t *testing.T, browser *http.Client, base, sessionID, query string) (int, sessionDetailJSON, string) {
	t.Helper()
	resp, err := browser.Get(base + "/api/sessions/" + sessionID + query)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out sessionDetailJSON
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode session detail: %v (%s)", err, raw)
		}
	}
	return resp.StatusCode, out, string(raw)
}

// seedPagingSession creates one session with n messages; message 1000 is a
// tool result larger than the API cap and one file change carries a large diff.
func seedPagingSession(t *testing.T, svc session.Service, n int) string {
	t.Helper()
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "paging"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		role, content := "user", fmt.Sprintf("message %d", i)
		if i%2 == 0 {
			role = "assistant"
		}
		if i == 1000 {
			role = "tool"
			content = strings.Repeat("t", 20000)
		}
		seq, err := svc.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: content}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.RecordFileChange(ctx, store.FileChangeIn{
		SessionID: id, Seq: 1, Path: "big.txt", Diff: strings.Repeat("d", 70000),
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// collectMessagePageSeqs walks every page from newest to oldest and returns the
// seqs page by page, each page oldest→newest.
func collectMessagePageSeqs(t *testing.T, browser *http.Client, base, sessionID string, limit int) [][]int {
	t.Helper()
	var pages [][]int
	query := fmt.Sprintf("?limit=%d", limit)
	for page := 0; ; page++ {
		status, detail, raw := getSessionDetail(t, browser, base, sessionID, query)
		if status != http.StatusOK {
			t.Fatalf("page %d: status %d body %s", page, status, raw)
		}
		seqs := make([]int, len(detail.Messages))
		for i, m := range detail.Messages {
			seqs[i] = m.Seq
		}
		pages = append(pages, seqs)
		if !detail.HasMore {
			if detail.NextCursor != nil {
				t.Fatalf("last page has next_cursor %q", *detail.NextCursor)
			}
			return pages
		}
		if detail.NextCursor == nil {
			t.Fatalf("page %d has_more without next_cursor", page)
		}
		query = "?limit=" + fmt.Sprint(limit) + "&before=" + *detail.NextCursor
		if page > 100 {
			t.Fatal("paging does not terminate")
		}
	}
}

// TestSessionDetailBoundedMemory covers the in-memory backend: first page is
// bounded and newest-first-selected but ordered oldest→newest, cursor pages
// cover the history exactly once, and tool content is capped with metadata.
func TestSessionDetailBoundedMemory(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{MaxMessagesPerSession: 4000})
	_, browser, base := startPagingServer(t, svc)
	sessionID := seedPagingSession(t, svc, 2000)

	status, first, raw := getSessionDetail(t, browser, base, sessionID, "")
	if status != http.StatusOK {
		t.Fatalf("detail: status %d body %s", status, raw)
	}
	if len(first.Messages) != 200 {
		t.Fatalf("first page has %d messages, want the default 200", len(first.Messages))
	}
	if first.Messages[0].Seq != 1801 || first.Messages[len(first.Messages)-1].Seq != 2000 {
		t.Fatalf("first page seq range %d..%d, want 1801..2000 oldest→newest",
			first.Messages[0].Seq, first.Messages[len(first.Messages)-1].Seq)
	}
	if !first.HasMore || first.NextCursor == nil {
		t.Fatalf("first page has_more=%v next_cursor=%v", first.HasMore, first.NextCursor)
	}

	pages := collectMessagePageSeqs(t, browser, base, sessionID, 250)
	// Pages arrive newest-first; prepending each older page rebuilds the full
	// history oldest→newest exactly once.
	var seqs []int
	for i := len(pages) - 1; i >= 0; i-- {
		seqs = append(seqs, pages[i]...)
	}
	if len(seqs) != 2000 {
		t.Fatalf("paged %d messages, want 2000", len(seqs))
	}
	for i, seq := range seqs {
		if seq != i+1 {
			t.Fatalf("message %d has seq %d: duplicate or omission", i, seq)
		}
	}
	for i := 0; i+1 < len(pages); i++ {
		if len(pages[i]) == 0 {
			t.Fatalf("page %d is empty", i)
		}
		if last := pages[i][0] - 1; last != pages[i+1][len(pages[i+1])-1] {
			t.Fatalf("page boundary %d/%d: older page ends at %d", pages[i][len(pages[i])-1], pages[i][0], pages[i+1][len(pages[i+1])-1])
		}
	}

	// The tool result at seq 1000 is delivered in a page, capped with the marker
	// and its original size.
	var toolContent string
	var toolBytes int
	cursor := ""
	for {
		query := ""
		if cursor != "" {
			query = "?before=" + cursor
		}
		status, page, raw := getSessionDetail(t, browser, base, sessionID, query)
		if status != http.StatusOK {
			t.Fatalf("page: %d %s", status, raw)
		}
		for _, m := range page.Messages {
			if m.Seq == 1000 {
				if !m.ContentTruncated || m.ContentBytes != 20000 {
					t.Fatalf("tool message truncation %v/%d, want true/20000", m.ContentTruncated, m.ContentBytes)
				}
				toolContent, toolBytes = m.Content, m.ContentBytes
			}
		}
		if !page.HasMore {
			break
		}
		cursor = *page.NextCursor
	}
	if toolContent == "" {
		t.Fatal("the tool message was never paged")
	}
	wantMarker := fmt.Sprintf("[content truncated: showing the first 8192 of %d bytes]", toolBytes)
	if !strings.Contains(toolContent, wantMarker) {
		t.Fatalf("tool content %q does not carry marker %q", toolContent[len(toolContent)-120:], wantMarker)
	}
	if len(toolContent) > 8192+len(wantMarker)+16 {
		t.Fatalf("tool content is not bounded: %d bytes", len(toolContent))
	}

	// A file change keeps its diff, capped with metadata.
	if len(first.FileChanges) != 1 {
		t.Fatalf("file changes %d, want 1", len(first.FileChanges))
	}
	change := first.FileChanges[0]
	if !change.DiffTruncated || change.DiffBytes != 70000 {
		t.Fatalf("diff truncation %v/%d, want true/70000", change.DiffTruncated, change.DiffBytes)
	}
	wantDiffMarker := fmt.Sprintf("[diff truncated: showing the first 65536 of %d bytes]", change.DiffBytes)
	if !strings.Contains(change.Diff, wantDiffMarker) {
		t.Fatalf("diff does not carry marker %q", wantDiffMarker)
	}
}

// TestSessionDetailPagingParams covers the query-parameter contract: limits,
// clamping, bad values and a small session that keeps the old shape.
func TestSessionDetailPagingParams(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{MaxMessagesPerSession: 4000})
	_, browser, base := startPagingServer(t, svc)
	sessionID := seedPagingSession(t, svc, 2000)

	if status, page, _ := getSessionDetail(t, browser, base, sessionID, "?limit=1"); status != http.StatusOK || len(page.Messages) != 1 || !page.HasMore {
		t.Fatalf("limit=1: status %d messages %d has_more %v", status, len(page.Messages), page.HasMore)
	}
	if status, page, _ := getSessionDetail(t, browser, base, sessionID, "?limit=999"); status != http.StatusOK || len(page.Messages) != 500 {
		t.Fatalf("limit=999: status %d messages %d, want the clamped 500", status, len(page.Messages))
	}
	for _, query := range []string{"?limit=0", "?limit=abc", "?limit=-3"} {
		status, _, raw := getSessionDetail(t, browser, base, sessionID, query)
		if status != http.StatusBadRequest || !strings.Contains(raw, "invalid limit") {
			t.Fatalf("%s: status %d body %s, want 400 invalid limit", query, status, raw)
		}
	}
	for _, query := range []string{"?before=garbage", "?before=" + "eA", "?before=" + "bTo"} {
		status, _, raw := getSessionDetail(t, browser, base, sessionID, query)
		if status != http.StatusBadRequest || !strings.Contains(raw, "invalid cursor") {
			t.Fatalf("%s: status %d body %s, want 400 invalid cursor", query, status, raw)
		}
	}

	// A session with at most one page keeps the historical shape: all messages,
	// oldest→newest, and no older page.
	ctx := context.Background()
	small, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "small"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		seq, _ := svc.NextSeq(ctx, small)
		role := "user"
		if i == 2 {
			role = "assistant"
		}
		if err := svc.AppendMessage(ctx, small, seq, store.Message{Role: role, Content: fmt.Sprintf("m%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	status, page, raw := getSessionDetail(t, browser, base, small, "")
	if status != http.StatusOK {
		t.Fatalf("small detail: %d %s", status, raw)
	}
	if len(page.Messages) != 2 || page.Messages[0].Content != "m1" || page.Messages[1].Content != "m2" {
		t.Fatalf("small messages %+v", page.Messages)
	}
	if page.HasMore || page.NextCursor != nil {
		t.Fatalf("small session has_more=%v next_cursor=%v", page.HasMore, page.NextCursor)
	}
	if page.Messages[0].ContentBytes != len("m1") || page.Messages[0].ContentTruncated {
		t.Fatalf("small message metadata %+v", page.Messages[0])
	}
}
