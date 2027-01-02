package turn

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// TeamRun is a turn that a team does. Its run lies on disk, see Dir: when that one is
// not over, the turn goes on with it.
type TeamRun struct {
	Card team.Card
	// Dir is the folder of the run, or "" for the one of this card in the project. A
	// Stored team has one for each conversation instead.
	Dir string
	// Turn hears the team that works, so that the page can stop a worker or raise the
	// money, and nil at the end. Board hears each change, at most twice a second, and
	// the report at the end. Both can be nil.
	Turn  func(t *team.Team)
	Board func(b team.Board, report string)
	// Stored says that the session belongs to a team of the database, so its runs are
	// kept there.
	Stored bool
	// Keep puts a worker that the user wants into the card of a Stored team. It can be
	// nil.
	Keep func(m team.Member) error
	// Closing says that Konsolai stops and not the user, so the run waits for them. It
	// can be nil.
	Closing func() bool
}

// WhyClosed is why a run waits that Konsolai left.
const WhyClosed = "Konsolai was closed."

// byTeam reports a turn that somebody else than the main model does.
func (req Request) byTeam() bool { return req.Team != nil || req.General != nil }

// TeamRunsDir holds the runs of the teams in one project.
func TeamRunsDir(project string) string {
	sum := sha256.Sum256([]byte(project))
	return filepath.Join(teamsDir(), hex.EncodeToString(sum[:8]))
}

// TeamRunDir is the run of one card in a project. There is one at a time.
func TeamRunDir(project, card string) string { return filepath.Join(TeamRunsDir(project), card) }

// TeamSessionDir is the run of one conversation of the page, so two conversations of
// a team can work at the same time.
func TeamSessionDir(sessionID string) string {
	return filepath.Join(teamsDir(), "sessions", filepath.Base(sessionID))
}

// DropTeamSession removes the run of a conversation that is deleted.
func DropTeamSession(sessionID string) error {
	if sessionID == "" {
		return nil
	}
	if err := team.Drop(TeamSessionDir(sessionID)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// teamRunSessions are the conversations of this database that have a run on disk. Runs of
// another database lie there too.
func teamRunSessions(ctx context.Context, svc session.Service) ([]store.Session, error) {
	dirs, err := os.ReadDir(filepath.Join(teamsDir(), "sessions"))
	if errors.Is(err, os.ErrNotExist) || svc == nil {
		return nil, nil
	}
	var out []store.Session
	for _, dir := range dirs {
		sess, serr := svc.SessionByID(ctx, dir.Name())
		if serr == nil {
			out = append(out, sess)
		} else if !errors.Is(serr, session.ErrSessionNotFound) {
			err = errors.Join(err, serr)
		}
	}
	return out, err
}

// TeamsAtWork are the conversations of teams that a Konsolai on this computer works on.
func TeamsAtWork(ctx context.Context, svc session.Service) ([]store.Session, error) {
	all, err := teamRunSessions(ctx, svc)
	return slices.DeleteFunc(all, func(one store.Session) bool { return !team.InUse(TeamSessionDir(one.ID)) }), err
}

// TeamsKeepHistory says that a team of this profile works in some Konsolai, so the whole
// history cannot be cleared now.
func TeamsKeepHistory(ctx context.Context, svc session.Service, profile string) (bool, error) {
	busy, err := TeamsAtWork(ctx, svc)
	return slices.ContainsFunc(busy, func(one store.Session) bool { return one.TeamID != nil && one.Profile == profile }), err
}

// ClearTeamRuns notes the conversations with a run on disk before some are deleted. The
// function it returns removes the runs of those that are gone then.
func ClearTeamRuns(ctx context.Context, svc session.Service) func(ctx context.Context) error {
	had, err := teamRunSessions(ctx, svc)
	return func(ctx context.Context) error {
		err := err
		for _, one := range had {
			if _, gone := svc.SessionByID(ctx, one.ID); errors.Is(gone, session.ErrSessionNotFound) {
				err = errors.Join(err, DropTeamSession(one.ID))
			}
		}
		return err
	}
}

// Prune applies the retention, also to what the runs of teams left on disk.
func Prune(ctx context.Context, svc session.Service, days int) error {
	drop := ClearTeamRuns(ctx, svc)
	if err := svc.PruneIfDue(ctx, days); err != nil {
		return err
	}
	if err := drop(ctx); err != nil {
		trace.Error("team", "the files of old runs", "error", err)
	}
	return nil
}

func teamsDir() string { return filepath.Join(memory.StateDir(), "teams") }

// teamTurn is what a team needs of the turn it runs in.
type teamTurn struct {
	// guard is nil without a folder.
	guard     *safety.Guard
	history   []llm.Message
	lead      *leadShared
	files     tools.FileLister
	rec       agent.Recorder
	mem       *memory.Guard
	sessionID string
	cwd       string
	asker     agent.Confirmer
	dec       intent.Decision
	lang      string
	stored    string
	// strangers says that the history can hold text that a team read of strangers.
	strangers bool
}

// teamCannot says why no team can work in this turn, or "".
func (r *Runner) teamCannot(req Request, tt teamTurn) string {
	switch {
	case !r.Profile.Agent.Team:
		return "teams are off; /set team on offers them"
	case r.Sandbox == nil || r.Profile.SandboxOff():
		return "a team needs the sandbox, and it is off"
	case req.Yes && !req.Attended, !agent.CanAsk(tt.asker):
		return "a team asks at the end, and nobody can answer here"
	}
	return ""
}

// teamFailed says why a team or a general lead could not start, and returns the exit
// code. The page shows the reason, so it has no words of the database and no home folder.
func (r *Runner) teamFailed(err error) int {
	if r.storeFailed(err) {
		return 1
	}
	r.lastReason = strings.TrimPrefix(err.Error(), "team: ")
	if home, herr := os.UserHomeDir(); herr == nil && len(home) > 1 {
		r.lastReason = strings.ReplaceAll(r.lastReason, home+"/", "~/")
	}
	fmt.Fprintln(r.errw(), "konsolai:", r.lastReason)
	if config.IsRemoteRefusal(err) {
		return 6
	}
	return 1
}

// runTeam lets a team do the turn. The lead is the agent of this turn: its messages,
// its actions and the files that the user keeps are stored like those of any other.
func (r *Runner) runTeam(ctx context.Context, req Request, tt teamTurn) (int, string, int, bool) {
	fail := func(err error) (int, string, int, bool) { return r.teamFailed(err), "", 0, false }
	if why := r.teamCannot(req, tt); why != "" {
		return fail(errors.New(why))
	}
	card, project := req.Team.Card, ""
	if tt.guard != nil {
		project = tt.guard.Root()
	}
	dir := cmp.Or(req.Team.Dir, TeamRunDir(project, card.Name))
	if req.Team.Stored {
		dir = TeamSessionDir(tt.sessionID)
	}
	tt.lead = &leadShared{}
	tt.strangers = r.heardStrangers(ctx, req, tt)
	log := r.beginTeamLog(ctx, req, tt)
	defer log.end()
	free, err := teamSlot(ctx, r.Profile.TeamRuns(), func() {
		log.queued(card)
		if !req.Team.Stored { // the page shows it in the card
			r.say(event.LevelInfo, "Waits for another team")
		}
	})
	if err != nil {
		return fail(err)
	}
	defer free()
	// "Stop the team" in a question of a worker ends the turn like every other stop.
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	var lead agent.Config
	o := r.teamOptions(ctx, req, tt, dir, &lead)
	o.Board, o.Quit, o.NoEnds = log.changed, quit, req.Team.Stored
	if req.Team.Stored {
		// As in every session of the page, a yes counts for the conversation.
		state, key := config.Runtime().Remote(), "team "+tt.sessionID
		o.Agreed = func(provider string) bool { asked, yes := state.Session(key, provider); return asked && yes }
		o.Agree = func(provider string) { state.RememberSession(key, provider, true) }
		const builder = "a worker that changes files" // no host has this name
		asked, yes := state.Session(key, builder)
		o.NoBuilder = asked && !yes
		if keep := req.Team.Keep; keep != nil {
			o.Builder = func(m *team.Member) {
				if m == nil {
					state.RememberSession(key, builder, false)
				} else if err := keep(*m); err != nil {
					r.warnLine("The builder is in this run, but not in the card of the team: " + err.Error())
				}
			}
		}
	}
	t, err := team.GoOn(ctx, o, card)
	if errors.Is(err, os.ErrNotExist) {
		t, err = team.New(ctx, o, card)
	} else if err == nil && t.Snapshot().Closed {
		// Konsolai ended before it could throw it away.
		t.Close()
		if err = team.Drop(dir); err == nil {
			t, err = team.New(ctx, o, card)
		}
	} else if err == nil {
		text := "the team " + card.Shown() + " goes on with the run that it did not finish"
		if t.Board().NewCard {
			text += ", with the new card"
		}
		r.say(event.LevelInfo, text)
	}
	if err != nil {
		return fail(err)
	}
	if s, ok := r.Sink.(interface{ TryFirst(on bool) }); ok {
		s.TryFirst(project != "")
	}
	log.works(t)
	if err = t.Begin(ctx); err == nil {
		r.waitingFor(t, func() { r.askTeamShared(ctx, tt, t.Snapshot().Card) })
		err = t.Run(ctx, req.Text, req.AfterStop)
	}
	t.Close()
	tt.lead.s.record(ctx, tt.rec)
	st := t.Snapshot()
	why := ""
	if err != nil && ctx.Err() == nil {
		why = strings.TrimPrefix(err.Error(), "agent: ")
	} else if err != nil && req.Team.Closing != nil && req.Team.Closing() {
		why = WhyClosed
	}
	log.over(t, dir, why)
	if st.Strangers[team.LeadName] && !req.Team.Stored {
		if err := keepStrangers(tt.sessionID); err != nil {
			r.warnLine("Konsolai could not note that this team read text of strangers: " + err.Error())
		}
	}
	if !req.Team.Stored {
		r.say(event.LevelMuted, teamMoney(st))
	}
	if st.Closed || len(st.Tasks) == 0 && len(st.Spent) == 0 && st.Halted == "" {
		if derr := team.Drop(dir); derr != nil {
			r.warnLine("the files of this team run could not be removed: " + derr.Error())
		}
	} else if !req.Team.Stored {
		r.say(event.LevelInfo, fmt.Sprintf(`the run of the team %s is not over: "/team %s <job>" goes on with it, "/team drop %s" throws it away`, card.Name, card.Name, card.Name))
	}
	if lead.Client == nil && ctx.Err() != nil {
		return 130, "", 0, false
	}
	if lead.Client == nil {
		return fail(err) // it did not get as far as the lead
	}
	recordFlow(ctx, lead, tt.dec, err)
	r.lastOutcome, r.lastStart = lead.Stats.Outcome, startOf(lead, err)
	if errors.Is(err, team.ErrHalted) || errors.Is(err, team.ErrMoney) {
		r.lastReason = err.Error()
		fmt.Fprintln(r.errw(), "konsolai: stopped:", r.lastReason)
		return 4, "", 0, false
	}
	code, answer, _, _ := r.afterRun(ctx, lead, err, tt.mem, tt.sessionID, tt.cwd, req.Trace)
	return code, answer, 0, false // the lead's talk is not in the window of the main model
}

// waitingFor books the questions in do as time that the lead waits for the user.
func (r *Runner) waitingFor(t *team.Team, do func()) {
	if ask := r.AskRemote; ask != nil {
		r.AskRemote = func(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
			defer t.Waits(team.LeadName)()
			return ask(ctx, q)
		}
		defer func() { r.AskRemote = ask }()
	}
	do()
}

// leadShared is what the lead got of the project.
type leadShared struct{ s *sharedTurn }

func (r *Runner) say(level, text string) {
	if r.Sink != nil {
		r.Sink.Emit(event.Notice{Level: level, Text: text})
	}
}

// teamMoney is what a run used so far.
func teamMoney(st *team.State) string {
	sum, each := 0.0, []string{}
	for _, name := range st.Card.Names() {
		sum += st.Spent[name]
		each = append(each, fmt.Sprintf("%s $%.2f", name, st.Spent[name]))
	}
	return fmt.Sprintf("team %s: $%.2f of $%.2f (%s)", st.Card.Shown(), sum, st.Card.Limits.Money, strings.Join(each, ", "))
}

// teamOptions gives a team the settings of this turn. lead becomes the configuration
// of the lead when it starts.
func (r *Runner) teamOptions(ctx context.Context, req Request, tt teamTurn, dir string, lead *agent.Config) team.Options {
	prof := r.Profile
	asker, _ := tt.asker.(agent.QuestionAsker)
	calls := r.agentCallTrace(ctx)
	sink := func(member string) event.Sink {
		if r.Sink == nil {
			return nil
		}
		return newMemberSink(r.Sink, member)
	}
	hide := append(r.hidden(), teamsDir())
	project := ""
	if tt.guard != nil {
		project = tt.guard.Root()
	}
	search := r.webSearch() // one yes counts for the whole conversation, as the question says
	return team.Options{
		Dir: dir, Project: project, Engine: r.Sandbox, Hide: hide, History: SanitizeAnswerHistory(tt.history), Strangers: tt.strangers, Room: limits.Shared().Room,
		Servers: teamServers(prof), Connect: r.teamServer, Share: r.teamShare(tt),
		Model: r.teamModel,
		Provider: func(name string) string {
			if m, ok := prof.Models[name]; ok && m.Remote() {
				return config.URLHost(m.Endpoint)
			}
			return ""
		},
		Ask: func(ctx context.Context, _ string, q interaction.Question) (interaction.Answer, error) {
			return asker.AskQuestion(ctx, q)
		},
		Tools: tools.Options{
			DisplayLines: prof.DisplayLines(), ShellDefaultTimeout: prof.ShellDefaultTimeout(), ShellMaxTimeout: prof.ShellMaxTimeout(),
			ShellWaitDelay: prof.ShellWaitDelay(), DisableWeb: !prof.WebOn(), Search: search,
			ExtraSensitive: prof.Safety.ExtraSensitivePaths, Config: r.Config, Look: prof.Looks(),
			StartApps: project != "" && r.Apps != nil && (!req.Yes || req.Attended) && agent.CanAsk(tt.asker),
		},
		Files: tt.files, WebCache: memory.NewWebCache(tt.mem),
		Guard: func() (*safety.Guard, error) {
			g, err := safety.NewAt(project, tt.cwd)
			if err == nil {
				g.SetExtraDeny(prof.Safety.ExtraReadDeny, prof.Safety.ExtraCommandDeny)
			}
			return g, err
		},
		Context: func(ctx context.Context, member string) context.Context {
			return trace.ByCaller(ctx, tt.sessionID, member)
		},
		Sink: sink, Say: r.sayWorker(), Recorder: tt.rec,
		Configure: func(m team.Member, cfg *agent.Config) {
			r.configureMember(m, cfg, tt.dec)
			if m.Name != team.LeadName {
				if (m.May == team.MayChange || m.May == team.MayRead) && project != "" && prof.Looks() {
					cfg.Look = r.teamLook(cfg.Client, m.Model)
				}
				out := sink(m.Name)
				cfg.CallTrace = func(call llm.CallTrace) {
					if out != nil {
						out.Emit(modelCallEvent(call))
					}
					if calls != nil {
						calls(m.Name, call)
					}
				}
				return
			}
			cfg.Prompt += "\n" + tt.lang
			cfg.MaxSteps *= 2 // giving out, waiting and joining are steps too
			cfg.HideStats, cfg.Plain, cfg.Trace = !prof.ShowStatsLine(), req.Plain, req.Trace
			cfg.SessionID, cfg.StoredTask, cfg.CallTrace = tt.sessionID, tt.stored, r.callTrace()
			cfg.Pictures, cfg.Pick = req.Pictures, req.pick
			if project != "" {
				cfg.Git, cfg.CanUndo = isGit(project), tt.mem.Store() != nil
				cfg.Look, cfg.Apps = r.teamLook(cfg.Client, m.Model), r.Apps
			}
			r.Serving = cfg.Serving
			*lead = *cfg
			lead.Recorder = tt.rec // that of the team saves the copy too, which is gone at the end
		},
		WorkLimit: buildWorkLimit, CheckLimit: checkLimit,
	}
}

// configureMember sets how the model of a member is called, as a build turn on it
// would. The effort changes the thinking, and max doubles the steps.
func (r *Runner) configureMember(m team.Member, cfg *agent.Config, dec intent.Decision) {
	prof, plan := r.Profile, effortPlanFor(m.Effort, r.Profile)
	dec.Intent = intent.Intent(cfg.Intent)
	cfg.ThinkingPolicy = policyFor(dec, prof, plan.think)
	cfg.ThinkingMaxTokens, cfg.PlanThink = prof.ThinkingMaxTokens(), prof.PlanThink()
	cfg.MaxSteps = prof.MaxStepsFor("build") * plan.stepsFactor
	cfg.Temperature, cfg.TopP = prof.TemperatureFor(cfg.Intent), prof.LLM.TopP
	cfg.TokenCap, cfg.ToolChoiceMode = prof.TokenCap(cfg.Intent), prof.ChatToolChoiceFor(m.Model)
	cfg.ElideTrigger, cfg.ElideTarget = prof.ElideTrigger(), prof.ElideTarget()
	cfg.IdenticalRejects = prof.IdenticalRejectLimit()
	cfg.AnswerPanel, cfg.JSONMaxLines = prof.AnswerPanelOn(), prof.JSONMaxLines()
	model := prof.Models[m.Model]
	cfg.Serving = agent.Model{Name: m.Model, ID: model.Model, Role: "main", Remote: model.Remote()}
}

// teamModel makes the model of a member. The team asks the user about its provider
// and holds its money.
func (r *Runner) teamModel(name, effort string) (team.Model, error) {
	if _, ok := ParseEffort(effort); effort != "" && !ok {
		return team.Model{}, fmt.Errorf("effort must be low, medium or max, got %q", effort)
	}
	policy := r.Profile.RemoteCallPolicyTeam(name)
	if err := policy(); err != nil {
		return team.Model{}, err
	}
	c, err := r.freshClient(name)
	if err != nil {
		return team.Model{}, err
	}
	m := r.Profile.Models[name]
	out := team.Model{Client: c, Price: ModelPricing(m), Policy: policy}
	if m.DayLimit > 0 {
		out.Spend = r.dayLimitGuard(name)
	}
	if m.Remote() {
		out.Provider = config.URLHost(m.Endpoint)
		out.OnUsage = func(u llm.Usage) {
			if n := u.PromptTokens + u.CompletionTokens; r.Runtime != nil {
				r.Runtime.Remote().NoteTokens(n)
			} else {
				config.NoteRemoteUsage(n)
			}
		}
	}
	return out, nil
}

// sayWorker shows a working task like a sub-agent.
func (r *Runner) sayWorker() func(starts bool, k team.Task) {
	var mu sync.Mutex
	since := map[string]time.Time{}
	return func(starts bool, k team.Task) {
		if r.Sink == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		name := k.Worker + ": " + k.ID
		if starts {
			since[k.ID] = time.Now()
			r.Sink.Emit(event.AgentStarted{Agent: k.Worker, Name: name, Task: k.Goal, StartedAt: time.Now().UTC().Format(time.RFC3339Nano)})
			return
		}
		status := event.AgentDone
		switch k.Status {
		case team.Failed:
			status = event.AgentFailed
		case team.Stopped, team.Paused:
			status = event.AgentStopped
		}
		r.Sink.Emit(event.AgentEnded{Agent: k.Worker, Name: name, Status: status, Error: k.Why, DurationMS: time.Since(since[k.ID]).Milliseconds()})
	}
}
