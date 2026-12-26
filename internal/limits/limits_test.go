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
	for _, n := range []*NoRoom{{Room: 100 << 20, reserve: 2 * gb}, {Own: true, All: 6 * gb, Limit: 7 * gb}} {
		if !strings.HasPrefix(n.Error(), "Not started: ") || !strings.HasPrefix(n.Model(), "Not started: ") {
			t.Errorf("%s / %s", n.Error(), n.Model())
		}
	}
	var l Limited
	if !errors.As(error(alone), &l) || !errors.As(error(&NoRoom{}), &l) {
		t.Error("not a Limited error")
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
