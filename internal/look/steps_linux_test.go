package look

import (
	"strings"
	"testing"
)

const menuPage = head + `<style>.terminal{overflow:hidden}a:hover{color:rgb(1,2,3)}#far{margin-top:3000px}.over{position:relative}.over i{position:absolute;inset:0}</style>
<button id="menu" aria-expanded="false">Menu</button><nav id="nav" hidden><a href="/other.html">Other page</a></nav>
<input id="name" value="old"><p id="hello"></p><button id="far">Far away</button><button id="off" disabled>Not yet</button>
<div class="over"><button id="under">Under</button><i></i></div>
<script>
const at = (id) => document.getElementById(id);
at("menu").onclick = (e) => { at("nav").hidden = !at("nav").hidden; at("menu").setAttribute("aria-expanded", String(!at("nav").hidden)); window.trusted = e.isTrusted; };
at("name").oninput = () => { at("hello").textContent = "Hello " + at("name").value; };
addEventListener("keydown", (e) => { if (e.key === "Escape") at("nav").hidden = true; });
at("far").onclick = () => { document.title = "Far"; };
</script></body></html>`

// A worker does what a user does, and reads from the page what it needs to know.
func TestSteps(t *testing.T) {
	t.Parallel()
	other := head + `<h1>The other page</h1></body></html>`
	for _, c := range []struct {
		name     string
		job      Job
		measured string
		want     []string
	}{
		{"click", Job{Steps: []Step{{Do: "click", On: "#menu"}}, Measure: `[document.getElementById("nav").hidden, window.trusted]`}, "[false,true]", []string{"Nothing wrong was found."}},
		{"words", Job{Steps: []Step{{Do: "click", On: "menu"}, {Do: "click", On: "Other page"}}, Measure: "document.querySelector('h1').textContent"}, `"The other page"`, []string{`"/other.html"`}},
		{"key", Job{Steps: []Step{{Do: "click", On: "#menu"}, {Do: "press", Text: "Escape"}}, Measure: "nav.hidden"}, "true", nil},
		{"tab", Job{Steps: []Step{{Do: "press", Text: "Tab"}, {Do: "press", Text: "Tab"}, {Do: "press", Text: "Shift+Tab"}}, Measure: "[document.activeElement.id, document.activeElement.matches(':focus-visible')]"}, `["menu",true]`, nil},
		{"enter", Job{Steps: []Step{{Do: "press", On: "#menu", Text: "Enter"}}, Measure: "nav.hidden"}, "false", nil},
		{"type", Job{Steps: []Step{{Do: "type", On: "#name", Text: "Ada é"}}, Measure: "hello.textContent"}, `"Hello Ada é"`, nil},
		{"hover", Job{Steps: []Step{{Do: "click", On: "#menu"}, {Do: "hover", On: "Other page"}}, Measure: "getComputedStyle(nav.firstChild).color"}, `"rgb(1, 2, 3)"`, nil},
		{"far", Job{Steps: []Step{{Do: "click", On: "Far away"}}, Measure: "document.title"}, `"Far"`, nil},
		{"function", Job{Measure: "async () => { await new Promise((r) => setTimeout(r, 50)); return { wide: innerWidth }; }", Width: 768}, `{"wide":768}`, []string{"desktop, 768 wide"}},
		{"small", Job{Measure: "innerWidth", Width: 320}, "320", []string{"phone, 320 wide"}},
		{"long", Job{Measure: "'a'.repeat(30e6)", Width: 390}, `"` + strings.Repeat("a", 4*maxMeasured-1), nil},
		{"throws", Job{Measure: "missing.thing"}, "it failed: ReferenceError: missing is not defined", nil},
		{"endless", Job{Measure: "new Promise(() => {})", Width: 390}, "it gave no answer in time", nil},
		{"no element", Job{Steps: []Step{{Do: "click", On: "#nobody"}, {Do: "press", Text: "Tab"}}}, "", []string{`A step did not work: "click #nobody" (nothing on the page has this selector or these words; the 1 steps after it were not done)`}},
		{"disabled", Job{Steps: []Step{{Do: "click", On: "#off"}}}, "", []string{"it is disabled"}},
		{"not visible", Job{Steps: []Step{{Do: "click", On: "#nav a"}}}, "", []string{"it is not visible"}},
		{"covered", Job{Steps: []Step{{Do: "click", On: "#under"}}}, "", []string{"something lies over it: i"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := try(t, plain(t), map[string]string{"index.html": menuPage, "other.html": other}, c.job)
			for _, v := range append([]View{firstOf(t, r)}, r.Views...) {
				if v.Measured != c.measured {
					t.Errorf("%s: measured %q, want %q", v.Name, v.Measured, c.measured)
				}
			}
			if c.job.Width > 0 && len(r.Views) != 1 {
				t.Errorf("%d screens", len(r.Views))
			}
			if c.measured != "" && !strings.Contains(r.Text(), "Measured on phone, ") && c.job.Width != 768 {
				t.Error("the model does not get it")
			}
			want(t, r, c.want...)
		})
	}
}

// What a page shows or keeps and must not leave the computer is not in a measure either.
func TestMeasureHidesSecrets(t *testing.T) {
	keys := []Secret{{Name: "KEY from .env", Value: "hunter2hunter2"}}
	for name, v := range map[string]View{
		"as it is":                {Measured: `"the key is hunter2hunter2"`},
		"another way to write it": {Measured: `"aHVudGVyMmh1bnRlcjI="`, Words: "the key is hunter2hunter2"},
	} {
		r := Report{Views: []View{v}}
		if why := r.Hide(keys); why == "" || r.Views[0].Measured != hidden {
			t.Errorf("%s: why %q, and the model gets %s", name, why, r.Text())
		}
	}
	r := Report{Views: []View{{Measured: "320"}}}
	if why := r.Hide(keys); why != "" || r.Views[0].Measured != "320" {
		t.Errorf("without a secret: why %q, and the model gets %s", why, r.Text())
	}
}

// An address without a page is told as that, and not as a page that is white.
func TestNoPage(t *testing.T) {
	t.Parallel()
	r := try(t, plain(t), map[string]string{"index.html": goodPage}, Job{Path: "/scratch/try.html"})
	want(t, r, `phone and desktop: There is no page at this address: "/scratch/try.html" (status 404)`)
	if !r.Missing() {
		t.Error("the report does not know it")
	}
	if r := try(t, plain(t), map[string]string{"index.html": goodPage}, Job{}); r.Missing() {
		t.Error("the page is there")
	}
}

func TestActsCheck(t *testing.T) {
	t.Parallel()
	for want, a := range map[string]Acts{
		"":                     {Steps: []Step{{Do: "click", On: "#a"}, {Do: "press", Text: "x"}, {Do: "type", On: "#a"}}, Width: 320, Measure: "1"},
		"width must be":        {Width: 20},
		"do must be":           {Steps: []Step{{Do: "drag", On: "#a"}}},
		"on is missing":        {Steps: []Step{{Do: "click"}}},
		"text must be a key":   {Steps: []Step{{Do: "press", Text: "Ctrl+W"}}},
		"at most 12 steps":     {Steps: make([]Step, 13)},
		"longer than 8000":     {Measure: strings.Repeat("a", 8001)},
		"step 1 is too long":   {Steps: []Step{{Do: "type", On: "#a", Text: strings.Repeat("a", 2001)}}},
		"step 2: do must be c": {Steps: []Step{{Do: "hover", On: "#a"}, {}}},
	} {
		err := a.Check()
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v", want, err)
		}
	}
}
