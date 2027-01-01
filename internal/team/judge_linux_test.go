package team

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func TestExamples(t *testing.T) {
	for _, kind := range exampleKinds {
		if got := example(kind); len(got) < 600 || strings.Contains(got, "\n## ") || !strings.Contains(got, "What spoils") {
			t.Errorf("%s: %d bytes", kind, len(got))
		}
	}
	if strings.Count(examplesText, "## ") != len(exampleKinds) || example("other") != "" {
		t.Error("the kinds and the file are not the same")
	}
}

func TestFirstScreen(t *testing.T) {
	for _, c := range []struct{ width, height, want int }{{1280, 5000, 800}, {1280, 700, 700}, {390, 4000, 780}} {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, c.width, c.height)), nil); err != nil {
			t.Fatal(err)
		}
		cut, err := firstScreen(b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := jpeg.DecodeConfig(bytes.NewReader(cut)); err != nil || got.Width != c.width || got.Height != c.want {
			t.Errorf("%d x %d became %d x %d: %v", c.width, c.height, got.Width, got.Height, err)
		}
	}
	if _, err := firstScreen([]byte("no picture")); err == nil {
		t.Error("that was a picture")
	}
}

// Before a designer finishes, somebody else judges the page, at most twice. A picture that it
// saves is a real one and comes with its work.
func TestDesignerIsJudged(t *testing.T) {
	b, c := designBench(t, true, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "ada", "goal": "Make the page."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("The page is there.")},
		"ada": {
			do("design_examples", obj{"kind": "product"}), write("index.html", shopPage),
			do(seePageName, obj{"save": "img/shop.jpg"}), do(seePageName, obj{"save": "../out.png"}), done("First."),
			write("index.html", strings.Replace(shopPage, "Save it", "Keep it", 1)), do(seePageName, obj{}), done("Second."),
			do(seePageName, obj{}), done("Third."),
		},
	})
	b.model.judge = []string{"1. The button is far from its words.", "1. The title says nothing.", "1. It must not come so far."}
	team := b.run(c)
	b.status(team, map[string]Status{"one": Joined})
	saw := strings.Join(b.model.results("ada"), "\n")
	for _, want := range []string{"Example A, calm and dark", "The picture is kept as img/shop.jpg.", "save needs a path in the project", "(look 1 of 2)", "far from its words", "(look 2 of 2)", "The title says nothing"} {
		if !strings.Contains(saw, want) {
			t.Errorf("the worker did not see %q", want)
		}
	}
	if len(b.model.judged) != 2 || strings.Contains(saw, "so far") {
		t.Errorf("it was judged %d times", len(b.model.judged))
	}
	if k := team.Snapshot().task("one"); strings.Join(k.Files, " ") != "img/shop.jpg index.html" || !strings.Contains(k.Report, "Third.") {
		t.Errorf("joined were %v with %q", k.Files, k.Report)
	}
}
