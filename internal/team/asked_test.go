package team

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAsks(t *testing.T) {
	s := &State{}
	for _, text := range []string{"Make the page for the shop.", "continue", " ", "Make the page for the shop.", "Add a link for Linux too."} {
		s.asks(text)
	}
	if got := strings.Join(s.Asked, "|"); got != "Make the page for the shop.|Add a link for Linux too." {
		t.Errorf("kept is %q", got)
	}
	for i := range 20 {
		s.asks(fmt.Sprintf("And now wish number %d.", i))
	}
	if len(s.Asked) != maxAsked || s.Asked[0] != "Make the page for the shop." || s.Asked[maxAsked-1] != "And now wish number 19." {
		t.Errorf("kept is %q", s.Asked)
	}
}

func TestCompare(t *testing.T) {
	team := &Team{st: &State{Asked: []string{"Make the page.", "Add a link for Linux too."}, Card: Card{Words: "A page to load the app."}}}
	if got := team.compare(); got != "" {
		t.Errorf("without a task the lead is asked: %s", got)
	}
	team.st.Tasks = []*Task{{ID: "a", Status: Joined}, {ID: "b", Status: Done}}
	if got := team.compare(); got != "" {
		t.Errorf("b is not joined yet, and the lead is asked: %s", got)
	}
	team.st.Tasks[1].Status = Stopped
	got := team.compare()
	for _, want := range []string{"- A page to load the app.\n- Make the page.\n- Add a link for Linux too.\n", "Never leave a point out"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in %s", want, got)
		}
	}
}

func TestLastLook(t *testing.T) {
	now := time.Now()
	s := &State{Card: Card{Workers: []Member{{Name: "ada", Title: "Design"}, {Name: "check"}}}}
	if got := s.lastLook(); got != "" {
		t.Errorf("nobody looked, and it says %q", got)
	}
	s.Pages = map[string]*Page{"ada": {At: now}, "check": {At: now.Add(-time.Minute), Found: []string{"a", "b"}}}
	if got := s.lastLook(); got != "Design looked at the page last: nothing wrong was found." {
		t.Error(got)
	}
	s.Pages["ada"].Why = "the browser does not start"
	if got := s.lastLook(); got != "check looked at the page last: 2 things can be wrong." {
		t.Error(got)
	}
}
