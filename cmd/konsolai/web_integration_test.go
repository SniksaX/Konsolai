package main

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/web"
)

func TestWebServeIntegration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	urlCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		_, err := web.Serve(ctx, web.RunOptions{
			Options: web.Options{
				Sessions: session.NewMemory(session.MemoryOptions{}),
				CWD:      t.TempDir(),
				Profile:  "default",
				Version:  "test",
				History:  "not-saved",
				Approval: "ask",
				Models:   []web.Model{{Name: "main", Model: "m", Status: "checking"}},
				Port:     0,
			},
			NoOpen: true,
		}, func(u string) { urlCh <- u })
		errCh <- err
	}()
	var tokenURL string
	select {
	case tokenURL = <-urlCh:
	case err := <-errCh:
		t.Fatalf("serve: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for URL")
	}
	u, err := url.Parse(tokenURL)
	if err != nil || u.Query().Get("token") == "" {
		t.Fatalf("token URL %q: %v", tokenURL, err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	resp, err := client.Get(tokenURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "<!doctype html>") {
		t.Fatalf("index status=%d body=%q", resp.StatusCode, string(body[:min(len(body), 120)]))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP %q", csp)
	}
	asset, err := client.Get("http://" + u.Host + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, asset.Body)
	asset.Body.Close()
	if asset.StatusCode != 200 || !strings.Contains(asset.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("asset status=%d type=%q", asset.StatusCode, asset.Header.Get("Content-Type"))
	}
	noCookie := &http.Client{}
	r, err := noCookie.Get("http://" + u.Host + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 401 {
		t.Fatalf("unauthenticated bootstrap status=%d", r.StatusCode)
	}
	cancel()
	select {
	case <-errCh:
	case <-time.After(3 * time.Second):
		t.Fatal("serve did not shut down")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
