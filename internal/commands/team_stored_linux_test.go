package commands

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
)

// The teams of the page work in the terminal too, for the project whose folder is open.
func TestTeamOfThePageInTheTerminal(t *testing.T) {
	url := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	b := newTeamBench(t)
	b.env.Profile.Name = "cmd-team-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	b.env.Runner.Profile.Name = b.env.Profile.Name
	b.env.Mem = memory.NewGuard(st, nil)
	svc := session.NewPostgres(st)
	p, err := svc.CreateSharedProject(ctx, b.env.Profile.Name, "Shop", projectRoot(b.dir))
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateSharedProject(ctx, b.env.Profile.Name, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	card := team.Card{Goal: "A small shop", Lead: team.Member{Model: "big"}, Limits: team.DefaultLimits,
		Workers: []team.Member{{Title: "API", Role: "You write the API.", Model: "small", May: team.MayChange}, {Title: "Page", Role: "You write the page.", Model: "far", May: team.MayChange}}}
	add := func(name string, project int64, general bool) {
		t.Helper()
		raw, _ := json.Marshal(card)
		if _, err := svc.CreateTeam(ctx, store.Team{Profile: b.env.Profile.Name, ProjectID: project, Name: name, Card: raw, General: general}); err != nil {
			t.Fatal(err)
		}
	}
	add("Shop", p.ID, false)
	add("Weekly numbers", p.ID, false)
	add("Over all", p.ID, true)
	add("Far away", other.ID, false)

	if code := b.run(); code != 0 {
		t.Fatal(b.err.String())
	}
	out := b.out.String()
	for _, want := range []string{"shop: A small shop (workers api, page; at most $2.00)\n", "shop: a team of the page has this name too; the file counts", "weekly-numbers: A small shop (workers api, page; at most $5.00), from the page"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "over-all") || strings.Contains(out, "far-away") {
		t.Errorf("a general lead or a team of another project is there:\n%s", out)
	}
	if code := b.run("far-away", "go"); code != 1 || !strings.Contains(b.err.String(), "there is no team card far-away") {
		t.Errorf("%d %s", code, b.err.String())
	}
	if code := b.run("weekly-numbers", "build it"); code != 0 || b.has("api.txt", "page.txt") != "api.txt page.txt" {
		t.Fatalf("exit %d, the project has %q\n%s", code, b.has("api.txt", "page.txt"), b.err.String())
	}
	if b.run("shop"); !strings.Contains(b.out.String(), "the file counts") {
		t.Errorf("/team shop does not say which one counts: %s", b.out.String())
	}
}
