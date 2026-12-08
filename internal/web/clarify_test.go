package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
	"github.com/jackc/pgx/v5/pgxpool"
)

// clarifyOptions are the three readings the scripted model offers.
var clarifyOptions = []string{"rename the file", "rename the function", "rename both"}

// clarifyTurn is the scripted act turn: one clarifying question before the
// plan, then the plan, the write and the finish call.
func clarifyTurn() []llm.Message {
	return append([]llm.Message{
		approvalToolCall("c1", "ask_clarification", map[string]any{
			"question": "Which rename do you mean?", "options": clarifyOptions,
		}),
	}, actWriteTurn()...)
}

// clarifyFrame is the clarify question payload with its option texts.
type clarifyFrame struct {
	QuestionID string   `json:"question_id"`
	Kind       string   `json:"kind"`
	Title      string   `json:"title"`
	Options    []string `json:"options"`
	Choices    []struct {
		Decision string `json:"decision"`
	} `json:"choices"`
}

func decodeClarify(t *testing.T, raw []byte) clarifyFrame {
	t.Helper()
	var q clarifyFrame
	if err := json.Unmarshal(raw, &q); err != nil {
		t.Fatalf("decode clarify question: %v (%s)", err, raw)
	}
	if q.Kind != "clarify" {
		t.Fatalf("question kind %q, want clarify: %s", q.Kind, raw)
	}
	if strings.Join(q.Options, "|") != strings.Join(clarifyOptions, "|") {
		t.Fatalf("question options %v, want %v", q.Options, clarifyOptions)
	}
	var decisions []string
	for _, c := range q.Choices {
		decisions = append(decisions, c.Decision)
	}
	if got := strings.Join(decisions, ","); got != "option_1,option_2,option_3,option_4,skip" {
		t.Fatalf("clarify choices %s", got)
	}
	return q
}

// lastToolResult is the content of the clarify tool result the model got.
func lastToolResult(t *testing.T, p *testsupport.ScriptedProvider, callID string) string {
	t.Helper()
	reqs := p.ChatRequests()
	for i := len(reqs) - 1; i >= 0; i-- {
		for _, m := range reqs[i] {
			if m.Role == llm.RoleTool && m.ToolCallID == callID {
				return m.Content
			}
		}
	}
	t.Fatalf("no tool result for %s reached the model", callID)
	return ""
}

// TestClarifyAnswerTextRules: the question frame carries the three options;
// text is refused with options 1 to 3, refused when empty or blank, and with
// option 4 it is trimmed, capped at 500 characters and reaches the model.
func TestClarifyAnswerTextRules(t *testing.T) {
	server := startApprovalServer(t, clarifyTurn()...)
	turnID := server.postTurn("rename it", "")
	stream := server.openEvents()
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	q := decodeClarify(t, frame.questionPayload(t))

	answer := func(decision, text string) (int, []byte) {
		body, _ := json.Marshal(map[string]string{"question_id": q.QuestionID, "decision": decision, "text": text})
		return server.postAnswer(turnID, string(body))
	}
	for _, d := range []string{"option_1", "option_2", "option_3", "skip"} {
		if status, raw := answer(d, "my own reading"); status != 400 {
			t.Fatalf("%s with text: status %d body %s, want 400", d, status, raw)
		}
	}
	for _, blank := range []string{"", "   \n\t "} {
		if status, raw := answer("option_4", blank); status != 400 {
			t.Fatalf("option_4 with %q: status %d body %s, want 400", blank, status, raw)
		}
	}
	long := "  rename only the " + strings.Repeat("x", 600) + "  "
	if status, raw := answer("option_4", long); status != 204 {
		t.Fatalf("option_4 with text: status %d body %s, want 204", status, raw)
	}

	plan, _ := nextQuestion(t, stream, "plan_approval")
	server.answerQuestion(turnID, plan.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")

	result := lastToolResult(t, server.provider, "c1")
	want := strings.TrimSpace(long)[:500]
	if !strings.Contains(result, want) || strings.Contains(result, want+"x") {
		t.Fatalf("clarify tool result does not carry the trimmed, capped text: %q", result)
	}
}

// TestClarifyTextRefusedForOtherKinds: a plan question refuses any text, even
// with a decision it offers.
func TestClarifyTextRefusedForOtherKinds(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID := server.postTurn("write a file", "")
	stream := server.openEvents()
	defer stream.close()
	plan, _ := nextQuestion(t, stream, "plan_approval")
	body := fmt.Sprintf(`{"question_id":%q,"decision":"approve","text":"go"}`, plan.QuestionID)
	if status, raw := server.postAnswer(turnID, body); status != 400 {
		t.Fatalf("plan answer with text: status %d body %s, want 400", status, raw)
	}
	server.answerQuestion(turnID, plan.QuestionID, "approve")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
}

// TestPendingClarifyAfterReload: a tab opened while the clarifying question is
// open finds it, with its options, in GET /api/turns/active and can answer it.
func TestPendingClarifyAfterReload(t *testing.T) {
	server := startApprovalServer(t, clarifyTurn()...)
	turnID := server.postTurn("rename it", "")
	stream := server.openEvents()
	_, frame := stream.collectUntilQuestion()
	asked := decodeClarify(t, frame.questionPayload(t))
	stream.close()

	active := server.activeTurnFor(turnID)
	if active == nil || active.PendingQuestion == nil {
		t.Fatalf("active turn %+v has no pending question", active)
	}
	pending := decodeClarify(t, active.PendingQuestion)
	if pending.QuestionID != asked.QuestionID {
		t.Fatalf("pending question id %q, want %q", pending.QuestionID, asked.QuestionID)
	}

	stream2 := server.openEventsForTurn(turnID)
	defer stream2.close()
	server.answerQuestion(turnID, pending.QuestionID, "option_2")
	// The new stream replays the open clarify question first.
	_, replayed := stream2.collectUntilQuestion()
	if got := decodeClarify(t, replayed.questionPayload(t)); got.QuestionID != asked.QuestionID {
		t.Fatalf("replayed question id %q, want %q", got.QuestionID, asked.QuestionID)
	}
	plan, _ := nextQuestion(t, stream2, "plan_approval")
	server.answerQuestion(turnID, plan.QuestionID, "approve")
	assertTurnEnd(t, stream2.collectUntilClosed(), 0, "finished")
	if result := lastToolResult(t, server.provider, "c1"); !strings.Contains(result, clarifyOptions[1]) {
		t.Fatalf("clarify tool result %q does not name option 2", result)
	}
}

// TestCancelWhileClarifyPending: cancel releases the clarifying question and
// ends the turn exactly like Stop (exit 130, aborted).
func TestCancelWhileClarifyPending(t *testing.T) {
	server := startApprovalServer(t, clarifyTurn()...)
	turnID, sessionID := server.postTurnIDs("rename it", "")
	stream := server.openEvents()
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	_ = decodeClarify(t, frame.questionPayload(t))
	server.cancelTurn(turnID)
	assertTurnEnd(t, stream.collectUntilClosed(), 130, "aborted")
	server.waitTurnDone(sessionID)
	assertNoFile(t, server, "a.txt")
}

// startClarifyPostgres is the clarify turn on a Postgres session store, so the
// agent's messages and actions are stored as in production.
func startClarifyPostgres(t *testing.T) (*approvalServer, *pgxpool.Pool) {
	t.Helper()
	st, pool := openR2PostgresStore(t)
	svc := session.NewPostgres(st)
	build := func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir,
		})
	}
	tune := func(o *web.Options) { o.Sessions = svc }
	return startApprovalSiteTuned(t, "ask", approvalActDecision, nil, tune, build, clarifyTurn()...), pool
}

// TestTrajectoryShowsTheClarifyQuestionAndChoice: the stored turn's Trajectory
// has one ask_clarification TOOL event whose call carries the question and the
// three options and whose result carries the chosen option.
func TestTrajectoryShowsTheClarifyQuestionAndChoice(t *testing.T) {
	server, _ := startClarifyPostgres(t)
	turnID, sessionID := server.postTurnIDs("rename it", "")
	stream := server.openEvents()
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	q := decodeClarify(t, frame.questionPayload(t))
	server.answerQuestion(turnID, q.QuestionID, "option_3")
	plan, _ := nextQuestion(t, stream, "plan_approval")
	server.answerQuestion(turnID, plan.QuestionID, "approve")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	server.waitTurnDone(sessionID)

	status, raw := server.getRaw("/api/sessions/" + sessionID + "/trajectory")
	if status != 200 {
		t.Fatalf("trajectory: %d %s", status, raw)
	}
	var body struct {
		Events []struct {
			Kind      string  `json:"kind"`
			Schema    string  `json:"schema"`
			Result    *string `json:"result"`
			ToolCalls []struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"tool_calls"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode trajectory: %v", err)
	}
	found := 0
	for _, ev := range body.Events {
		if ev.Kind != "TOOL" || ev.Schema != "ask_clarification" {
			continue
		}
		found++
		args := ""
		for _, c := range ev.ToolCalls {
			args += c.Arguments
		}
		if !strings.Contains(args, "Which rename do you mean?") {
			t.Fatalf("clarify event args %q miss the question", args)
		}
		for _, o := range clarifyOptions {
			if !strings.Contains(args, o) {
				t.Fatalf("clarify event args %q miss option %q", args, o)
			}
		}
		if ev.Result == nil || !strings.Contains(*ev.Result, "option 3") || !strings.Contains(*ev.Result, clarifyOptions[2]) {
			t.Fatalf("clarify event result %v does not carry the choice", ev.Result)
		}
	}
	if found != 1 {
		t.Fatalf("%d ask_clarification TOOL events, want 1: %s", found, raw)
	}
}

// TestClarifyTypedTextIsMasked: a fake key typed as "something else" is
// masked like a user message in the live frames and the session history.
func TestClarifyTypedTextIsMasked(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	server, pool := startClarifyPostgres(t)
	turnID, sessionID := server.postTurnIDs("rename it", "")
	stream := server.openEvents()
	defer stream.close()
	frames, frame := stream.collectUntilQuestion()
	q := decodeClarify(t, frame.questionPayload(t))
	body, _ := json.Marshal(map[string]string{"question_id": q.QuestionID, "decision": "option_4", "text": "use the key " + key})
	if status, raw := server.postAnswer(turnID, string(body)); status != 204 {
		t.Fatalf("option_4 answer: status %d body %s", status, raw)
	}
	plan, more := nextQuestion(t, stream, "plan_approval")
	frames = append(frames, more...)
	server.answerQuestion(turnID, plan.QuestionID, "approve")
	frames = append(frames, stream.collectUntilClosed()...)
	server.waitTurnDone(sessionID)
	for _, f := range frames {
		if strings.Contains(string(f.Data), key) {
			t.Fatalf("live %s frame carries the typed key: %s", f.Type, f.Data)
		}
	}
	status, detail := server.getRaw("/api/sessions/" + sessionID)
	if status != 200 {
		t.Fatalf("session detail: %d %s", status, detail)
	}
	if !strings.Contains(string(detail), "use the key") {
		t.Fatalf("session detail misses the typed answer: %.400s", detail)
	}
	if strings.Contains(string(detail), key) {
		t.Fatal("session detail carries the typed key")
	}
	var stored string
	if err := pool.QueryRow(context.Background(),
		`SELECT string_agg(content, ' ') FROM messages WHERE role = 'tool'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored, "use the key") || strings.Contains(stored, key) {
		t.Fatalf("stored tool message is not the masked typed answer: %q", stored)
	}
}
