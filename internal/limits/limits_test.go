package limits

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTexts(t *testing.T) {
	const gb = 1 << 30
	alone := &Stop{Used: 7 * gb, All: 7*gb + 1<<20, Limit: 7 * gb, After: 48 * time.Second}
	if got := alone.Error(); got != "Stopped at 7.0 GB of memory after 48 s. Your computer was protected." {
		t.Error(got)
	}
	if got := alone.Model(); got != "Stopped: this command used more than 7.0 GB of memory. The same code will do it again. Look for an endless loop or a list that keeps growing." {
		t.Error(got)
	}
	shared := &Stop{Used: 4 * gb, All: 7 * gb, Limit: 7 * gb, After: 3 * time.Second, Scarce: true}
	for _, text := range []string{shared.Error(), shared.Model()} {
		if !strings.Contains(text, "4.0 GB") || !strings.Contains(text, "7.0 GB") || !strings.Contains(text, "commands and apps of Konsolai") {
			t.Error(text)
		}
	}
	if !strings.Contains(shared.Error(), "close some") {
		t.Error(shared.Error())
	}
	for _, n := range []*NoRoom{{Own: true, All: 6 * gb, Limit: 7 * gb}, {Free: 400 << 20}, {App: true}, {Busy: true}} {
		if !strings.HasPrefix(n.Error(), "Not started: ") || !strings.HasPrefix(n.Model(), "Not started: ") {
			t.Errorf("%s / %s", n.Error(), n.Model())
		}
		if low := !n.Own; low != (strings.Contains(n.Error(), "PC is low on memory") && strings.Contains(n.Error(), "Closing programs or browser tabs helps.")) ||
			low != (strings.Contains(n.Model(), "PC is low on memory") && strings.Contains(n.Model(), "closing programs helps")) {
			t.Errorf("%s / %s", n.Error(), n.Model())
		}
	}
	small := &Stop{Used: 256 << 20, All: 256 << 20, Limit: 256 << 20, After: 2 * time.Second, Scarce: true, Small: true}
	if got := small.Error(); got != "Stopped at 256 MB of memory after 2.0 s. Your PC is low on memory, so a command gets no more now. Closing programs or browser tabs helps." {
		t.Error(got)
	}
	if got := small.Model(); strings.Contains(got, "endless") || !strings.Contains(got, "do not change the code") || !strings.Contains(got, "low on memory") {
		t.Error(got)
	}
	var l Limited
	if !errors.As(error(alone), &l) || !errors.As(error(&NoRoom{}), &l) {
		t.Error("not a Limited error")
	}
}

// A look can find a little less than the limit. Every text names one size.
func TestStopNamesOneSize(t *testing.T) {
	alone := &Stop{Used: 79 << 20, All: 80 << 20, Limit: 80 << 20}
	if at := Size(alone.At()); at != "80 MB" || !strings.HasPrefix(alone.Error(), "Stopped at "+at+" of memory") {
		t.Errorf("at %s, but %q", at, alone.Error())
	}
	shared := &Stop{Used: 60 << 20, All: 100 << 20, Limit: 100 << 20}
	if at := Size(shared.At()); at != "60 MB" || !strings.HasPrefix(shared.Error(), "Stopped at "+at+" of memory") {
		t.Errorf("at %s, but %q", at, shared.Error())
	}
}

func TestParseSize(t *testing.T) {
	for text, want := range map[string]int64{"": 0, "auto": 0, "4GB": 4 << 30, " 4 gb ": 4 << 30, "4g": 4 << 30, "1.5GB": 3 << 29, "1500MB": 1500 << 20, "512MiB": 512 << 20} {
		if got, err := ParseSize(text); err != nil || got != want {
			t.Errorf("%q: %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"off", "4", "GB", "-4GB", "100MB", "4TB", "NaNGB", "1e30GB", "0"} {
		if got, err := ParseSize(text); err == nil {
			t.Errorf("%q: %d", text, got)
		}
	}
}
