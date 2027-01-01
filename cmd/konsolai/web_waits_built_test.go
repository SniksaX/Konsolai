package main

import (
	"bufio"
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Ctrl+C ends the built program while it waits for a database that is not there yet.
func TestBuiltWebStopsWaitingForTheDatabase(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(60*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, e2eKonsolai(t), "web", "--no-open")
	cmd.Dir = t.TempDir()
	cmd.Env = append(e2eChildEnv(t, t.TempDir()), "KONSOLAI_DATABASE_URL=postgres://u:p@"+address+"/d?sslmode=disable")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(stderr).ReadString('\n')
	if !strings.Contains(line, "the database is not ready yet; waiting up to 10 seconds, Ctrl+C stops") {
		t.Errorf("it said %q", line)
	}
	from := time.Now()
	_ = cmd.Process.Signal(os.Interrupt)
	_ = cmd.Wait()
	if code, took := cmd.ProcessState.ExitCode(), time.Since(from); code != 130 || took > scaledTestWait(3*time.Second) {
		t.Errorf("exit %d after %s", code, took)
	}
}
