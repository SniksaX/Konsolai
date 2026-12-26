package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The model learns why the app does not run, and the user reads it.
func TestStartAppAtTheMemoryLimit(t *testing.T) {
	for name, c := range map[string]struct {
		o                   limits.Options
		meta, model, person string
	}{
		"stopped": {limits.Options{NoSystemd: true, Max: 80 << 20}, "stopped at 80 MB",
			"Stopped: this command used more than 80 MB of memory.", "your app was stopped at 80 MB of memory after "},
		"no room": {limits.Options{NoSystemd: true, Free: func() int64 { return 600 << 20 }}, "not started: too little free memory",
			"The app was not started. Not started: this PC is low on memory, so no app starts now.", "Not started: your PC is low on memory, and an app needs more than is left."},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, rec, root := appConfig(t)
			cfg.Apps.Limits = limits.New(c.o)
			grow.Copy(t, root)
			sink := &noticeSink{}
			cfg.Confirmer, cfg.Sink, cfg.Out, cfg.Err = &planUser{answers: []interaction.Answer{answer(interaction.ChoiceApprove, "")}}, sink, io.Discard, io.Discard
			if err := StartApp(context.Background(), cfg, tools.StartCommand{Command: "GROW_MB=200 ./grow"}); err != nil {
				t.Fatal(err)
			}
			row := rec.startRow(t)
			if !row.IsError || row.Meta != c.meta || !strings.Contains(row.Output, c.model) || !strings.Contains(rec.msgs[0].Content, c.model) {
				t.Errorf("row %+v, messages %+v", row, rec.msgs)
			}
			if last, ok := sink.events[len(sink.events)-1].(event.Notice); !ok || !strings.HasPrefix(last.Text, c.person) {
				t.Errorf("the user read %+v", sink.events)
			}
		})
	}
}

func TestWhyNoCheck(t *testing.T) {
	for err, want := range map[error]string{
		&limits.Stop{Used: 7 << 30, All: 7 << 30, Limit: 7 << 30}: "it was stopped at 7.0 GB of memory",
		&limits.NoRoom{}:            "too little memory is free",
		errors.New("sandbox: gone"): "gone",
	} {
		if got := whyNoCheck(fmt.Errorf("%w", err)); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
