package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/pdftext/pdftest"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// testReader reads with a real sandbox. With KONSOLAI_TEST_SANDBOX set, as in
// CI, a machine without one fails.
func testReader(t *testing.T, tool string) *Reader {
	t.Helper()
	engine := sandbox.New(sandbox.Options{Dir: filepath.Join(t.TempDir(), "sandbox")})
	if s := engine.Status(context.Background()); s.State != sandbox.Active {
		if os.Getenv("KONSOLAI_TEST_SANDBOX") != "" {
			t.Fatal("no sandbox: ", s.Reason)
		}
		t.Skip("no sandbox: ", s.Reason)
	}
	if tool == "" {
		if tool = sandbox.SystemTool("pdftotext"); tool == "" {
			t.Skip("pdftotext is not installed")
		}
	}
	return newReader(engine, func() string { return tool }, filepath.Join(t.TempDir(), "pdf"))
}

func TestTextOfAPDF(t *testing.T) {
	r := testReader(t, "")
	for _, c := range []struct {
		name string
		pdf  []byte
		want string
		err  error
	}{
		{"normal", pdftest.Make("The code word is heron.\nSecond line", "Page two"), "The code word is heron.\nSecond line", nil},
		{"with a few bytes before", append([]byte("\n\n"), pdftest.Make("The code word is heron.")...), "heron", nil},
		{"scanned", pdftest.Make("", "", ""), "", ErrNoText},
		{"broken", append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("\x00\xff rubbish "), 500)...), "", ErrBroken},
		{"only a header", []byte("%PDF-1.4\n"), "", ErrBroken},
		{"too large", make([]byte, MaxBytes+1), "", ErrSize},
	} {
		text, err := r.Text(context.Background(), c.pdf)
		if !errors.Is(err, c.err) || !strings.Contains(string(text), c.want) || err != nil && text != nil {
			t.Errorf("%s: %q %v", c.name, text, err)
		}
	}
	if left, err := os.ReadDir(r.dir); err != nil || len(left) != 0 {
		t.Errorf("left behind: %v %v", left, err)
	}
}

func TestPDFWithThousandsOfPages(t *testing.T) {
	r := testReader(t, "")
	page := strings.Repeat("Some words of a long book that nobody reads.\n", 20)
	pages := make([]string, 4000)
	for i := range pages {
		pages[i] = fmt.Sprintf("Page %d of the book\n%s", i+1, page)
	}
	began := time.Now()
	text, err := r.Text(context.Background(), pdftest.Make(pages...))
	if err != nil || !bytes.Contains(text, []byte("Page 4000 of the book")) {
		t.Fatalf("%d bytes, %v", len(text), err)
	}
	t.Logf("%d pages, %d KB of text in %s", len(pages), len(text)>>10, time.Since(began).Round(time.Millisecond))
	for i := range pages {
		pages[i] += page
	}
	if text, err := r.Text(context.Background(), pdftest.Make(pages...)); !errors.Is(err, ErrTooLong) || text != nil {
		t.Errorf("more text than fits: %d bytes, %v", len(text), err)
	}
}

// The program that reads a PDF is not trusted.
func TestPDFReaderIsLocked(t *testing.T) {
	run := func(r *Reader) (string, error) {
		text, err := r.Text(context.Background(), []byte("%PDF-1.4"))
		return string(text), err
	}
	shell := func(line string) *Reader { return testReader(t, "/usr/bin/bash -c '"+line+"' bash") }

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	got, err := run(shell(fmt.Sprintf("cat /proc/net/dev; (echo x >/dev/tcp/127.0.0.1/%d) && echo CONNECTED; echo x >>/box/shared/in.pdf && echo CHANGED; echo end", port)))
	if err != nil || !strings.Contains(got, "end") || strings.Contains(got, "CONNECTED") || strings.Contains(got, "CHANGED") || strings.Count(got, ":") != 1 {
		t.Errorf("%q %v", got, err)
	}
	if got, err := run(shell("ulimit -v")); err != nil || strings.TrimSpace(got) != fmt.Sprint(maxMemory>>10) {
		t.Errorf("memory: %q %v", got, err)
	}
	// tail keeps everything that has no line end.
	if got, err := run(shell("head -c 3000000000 /dev/zero | tail -n 1 | wc -c; [ ${PIPESTATUS[1]} = 0 ]")); err == nil {
		t.Errorf("more memory than allowed: %q", got)
	}
	slow := shell("sleep 60; echo late")
	slow.time = 500 * time.Millisecond
	began := time.Now()
	if got, err := run(slow); !errors.Is(err, ErrTime) || time.Since(began) > 10*time.Second {
		t.Errorf("time: %q %v after %s", got, err, time.Since(began))
	}
	ctx, stop := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer stop()
	if _, err := shell("sleep 60").Text(ctx, []byte("%PDF-1.4")); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrTime) {
		t.Errorf("a caller that gives up: %v", err)
	}
}

type noBox struct{ sandbox.Engine }

func (noBox) Status(context.Context) sandbox.Status {
	return sandbox.Status{State: sandbox.Unavailable, Reason: "bubblewrap is not installed", Fix: "install the bubblewrap package, then start Konsolai again"}
}

func TestPDFNeedsTheSandboxAndTheTool(t *testing.T) {
	r := newReader(noBox{}, func() string { t.Error("read without a sandbox"); return "" }, t.TempDir())
	_, err := r.Text(context.Background(), pdftest.Make("a"))
	var no *NoSandboxError
	if !errors.As(err, &no) || !strings.Contains(err.Error(), "bubblewrap is not installed. To fix it, install the bubblewrap package") {
		t.Error(err)
	}
	r = testReader(t, "x")
	r.tool = func() string { return "" }
	if _, err := r.Text(context.Background(), pdftest.Make("a")); !errors.Is(err, ErrNoTool) || !strings.Contains(err.Error(), "poppler-utils") {
		t.Error(err)
	}
}
