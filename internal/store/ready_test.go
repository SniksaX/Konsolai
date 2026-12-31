package store

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

// fakeDatabase answers every connection with do and returns its address.
func fakeDatabase(t *testing.T, do func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				do(c)
			}()
		}
	}()
	return l.Addr().String()
}

// says reads the first message of a client and answers with an error of Postgres.
func says(code string) func(net.Conn) {
	return func(c net.Conn) {
		b := pgproto3.NewBackend(c, c)
		if _, err := b.ReceiveStartupMessage(); err != nil {
			return
		}
		b.Send(&pgproto3.ErrorResponse{Severity: "FATAL", Code: code, Message: "no"})
		_ = b.Flush()
	}
}

// closedPort is an address where nobody listens.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func at(address string) string { return "postgres://u:p@" + address + "/d?sslmode=disable" }

func TestNotReady(t *testing.T) {
	for name, tc := range map[string]struct {
		address string
		want    bool
	}{
		"nobody listens":       {closedPort(t), true},
		"closed at once":       {fakeDatabase(t, func(net.Conn) {}), true},
		"it is starting":       {fakeDatabase(t, says(startingUp)), true},
		"a wrong password":     {fakeDatabase(t, says("28P01")), false},
		"no such database":     {fakeDatabase(t, says("3D000")), false},
		"it never says a word": {fakeDatabase(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) }), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, err := Open(context.Background(), at(tc.address))
			if err == nil {
				s.Close()
				t.Fatal("it opened")
			}
			if got := NotReady(err); got != tc.want {
				t.Errorf("%v: %v", got, err)
			}
		})
	}
}

func TestOpenWhenReadyGivesUp(t *testing.T) {
	waits := 0
	count := func() { waits++ }
	if _, err := OpenWhenReady(context.Background(), at(fakeDatabase(t, says("28P01"))), time.Minute, count); err == nil || waits != 0 {
		t.Errorf("a wrong password: %v, waited %d times", err, waits)
	}
	if _, err := OpenWhenReady(context.Background(), at(closedPort(t)), 600*time.Millisecond, count); !NotReady(err) || waits != 1 {
		t.Errorf("nobody comes: %v, said it %d times", err, waits)
	}
	ctx, stop := context.WithCancel(context.Background())
	if _, err := OpenWhenReady(ctx, at(closedPort(t)), time.Minute, stop); !errors.Is(err, context.Canceled) {
		t.Errorf("a stop: %v", err)
	}
}

// The database comes while Konsolai waits: the first connections are closed.
func TestOpenWhenReady(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	address, err := url.Parse(raw)
	if err != nil {
		t.Fatal("bad test address")
	}
	real := address.Host
	ready := make(chan struct{})
	address.Host = fakeDatabase(t, func(c net.Conn) {
		select {
		case <-ready:
		default:
			return
		}
		to, err := net.Dial("tcp", real)
		if err != nil {
			return
		}
		defer to.Close()
		go func() { _, _ = io.Copy(to, c) }()
		_, _ = io.Copy(c, to)
	})
	s, err := OpenWhenReady(context.Background(), address.String(), 30*time.Second, func() { close(ready) })
	if err != nil {
		t.Fatal(strings.ReplaceAll(err.Error(), raw, "<url>"))
	}
	s.Close()
}
