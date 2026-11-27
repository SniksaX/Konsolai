package ui

import (
	"bytes"
	"testing"

	cmdresult "github.com/SniksaX/Konsolai/internal/result"
)

func TestResultRenderTableAndKeyValues(t *testing.T) {
	restore := ForceTheme(Palette{})
	defer restore()
	var out bytes.Buffer
	rend := NewResultRenderer(ResultOptions{Out: &out})
	err := rend.Render(cmdresult.Result{Items: []cmdresult.Item{
		cmdresult.Table{
			Columns: []cmdresult.Column{{Align: cmdresult.AlignRight}, {}, {}, {}, {}, {}},
			Rows: [][]cmdresult.Cell{{
				{Text: "1"}, {Text: "2h", Style: cmdresult.StyleMuted}, {Text: "answer", Style: cmdresult.StyleAccent},
				{Text: "finished", Style: cmdresult.StyleMuted}, {Text: "first session"}, {Text: "/work/project"},
			}},
		},
		cmdresult.KeyValues{Rows: []cmdresult.KeyValue{
			{Key: "version", Value: "test"},
			{Key: "fast_model", Value: "not configured", Style: cmdresult.StyleMuted},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := "1  2h  answer  finished  first session  /work/project\n" +
		"version    test\n" +
		"fast_model not configured\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}

func TestResultRenderStatusAndNotice(t *testing.T) {
	restore := ForceTheme(Palette{})
	defer restore()
	var out, errb bytes.Buffer
	rend := NewResultRenderer(ResultOptions{Out: &out, Err: &errb})
	err := rend.Render(cmdresult.Result{Items: []cmdresult.Item{
		cmdresult.Status{Checks: []cmdresult.Check{
			{Level: cmdresult.LevelOK, Label: "config file", Detail: "/tmp/config.yaml"},
			{Level: cmdresult.LevelWarn, Label: "database", Detail: "not configured", Fix: "database.url"},
			{Level: cmdresult.LevelFail, Label: "main endpoint", Detail: "unreachable", Fix: "roles.main"},
		}},
		cmdresult.Notice{Level: cmdresult.LevelWarn, Text: "careful"},
		cmdresult.Error{Text: "boom"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	wantOut := "✓  config file       /tmp/config.yaml\n" +
		"!  database          not configured\n" +
		"   fix: database.url\n" +
		"✗  main endpoint     unreachable\n" +
		"   fix: roles.main\n" +
		"careful\n"
	if out.String() != wantOut {
		t.Fatalf("out got %q want %q", out.String(), wantOut)
	}
	if errb.String() != "boom\n" {
		t.Fatalf("err %q", errb.String())
	}
}

func TestResultRenderTextDiffAndList(t *testing.T) {
	restore := ForceTheme(Palette{})
	defer restore()
	var out bytes.Buffer
	rend := NewResultRenderer(ResultOptions{Out: &out, Plain: true})
	err := rend.Render(cmdresult.Result{Items: []cmdresult.Item{
		cmdresult.Text{Text: "hello\n"},
		cmdresult.Diff{Files: []cmdresult.FileDiff{{Path: "a.txt", Diff: "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n"}}},
		cmdresult.List{Items: []string{"one", "two"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := "hello\n" +
		"a.txt\n" +
		"--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n\n" +
		"- one\n- two\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}

func TestResultRenderHeadingMetaAndNoPad(t *testing.T) {
	restore := ForceTheme(Palette{})
	defer restore()
	var out bytes.Buffer
	rend := NewResultRenderer(ResultOptions{Out: &out})
	err := rend.Render(cmdresult.Result{Items: []cmdresult.Item{
		cmdresult.Heading{Text: "stats  week"},
		cmdresult.Table{
			NoPad: true,
			Columns: []cmdresult.Column{
				{Header: "model", Style: cmdresult.StyleHeading},
				{Header: "calls", Align: cmdresult.AlignRight, Style: cmdresult.StyleHeading},
			},
			Rows: [][]cmdresult.Cell{
				{{Text: "main", Style: cmdresult.StyleMuted}, {Text: "2", Style: cmdresult.StyleMeta}},
				{{Text: "long-name", Style: cmdresult.StyleMuted}, {Text: "10", Style: cmdresult.StyleMeta}},
			},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := "stats  week\n" +
		"model      calls\n" +
		"main       2\n" +
		"long-name  10\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}

func TestResultRenderRuns(t *testing.T) {
	restore := ForceTheme(Palette{})
	defer restore()
	var out bytes.Buffer
	rend := NewResultRenderer(ResultOptions{Out: &out})
	err := rend.Render(cmdresult.Result{Items: []cmdresult.Item{
		cmdresult.Runs{Runs: []cmdresult.Run{
			{Text: "  /help"},
			{Text: " <n>", Style: cmdresult.StyleMeta},
			{Text: "      "},
			{Text: "Show this list", Style: cmdresult.StyleMuted},
			{Text: "\n"},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := "  /help <n>      Show this list\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}
