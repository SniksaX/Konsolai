package commands

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func runStats(ctx context.Context, env *Env, args []string) int {
	res, err := statsData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// statsData is the typed data path for /stats: one Heading plus one Table per
// block, with Meta-styled right-aligned numerics and muted labels.
func statsData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	if len(args) > 1 {
		return result.Result{Items: []result.Item{result.Error{Text: "usage: /stats [today|week|all]"}}, ExitCode: 2}, nil
	}
	window := "week"
	if len(args) == 1 {
		window = strings.ToLower(strings.TrimSpace(args[0]))
	}
	since, label, ok := statsSince(window, time.Now())
	if !ok {
		return result.Result{Items: []result.Item{result.Error{Text: "usage: /stats [today|week|all]"}}, ExitCode: 2}, nil
	}
	if env == nil || env.Mem == nil || env.Mem.Service() == nil || env.Mem.InMemory() {
		if env == nil {
			return result.Result{ExitCode: 1}, nil
		}
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "stats need the database (memory is not configured)"}}, ExitCode: 1}, nil
	}
	rep, err := env.Mem.Service().UsageReport(ctx, since)
	if err != nil {
		env.Mem.Fail(err)
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "stats need the database (memory is not configured)"}}, ExitCode: 1}, nil
	}
	return result.Result{Items: statsItems(label, rep, modelCosts(env.Profile, rep.Models))}, nil
}

// modelCosts is the cost of each row, "-" for a local model or one without a
// price, or nil when no row has a cost.
func modelCosts(c config.Config, rows []store.ModelStat) []string {
	out := make([]string, len(rows))
	priced := false
	for i, r := range rows {
		out[i] = "-"
		m, _ := c.ModelFor(r.Model, r.Endpoint)
		if cost, ok := turn.ModelPricing(m).Cost(r.PromptTokens, r.CachedTokens, r.CompletionTokens); ok {
			out[i], priced = event.FormatUSD(cost), true
		}
	}
	if !priced {
		return nil
	}
	return out
}

// statsItems builds the heading/table sequence of the historical /stats page.
// The cost column is there only when a model has a cost.
func statsItems(window string, rep store.UsageReport, costs []string) []result.Item {
	think := modelsHaveThink(rep.Models)
	modelHeaders := []string{"model", "calls", "prompt", "completion", "tok/s", "p50 ms", "p95 ms"}
	modelRight := []bool{false, true, true, true, true, true, true}
	if think {
		modelHeaders = []string{"model", "calls", "prompt", "completion", "think", "tok/s", "p50 ms", "p95 ms"}
		modelRight = []bool{false, true, true, true, true, true, true, true}
	}
	modelTable := modelRows(rep.Models, think)
	if costs != nil {
		modelHeaders, modelRight = append(modelHeaders, "cost"), append(modelRight, true)
		for i := range modelTable {
			modelTable[i] = append(modelTable[i], costs[i])
		}
	}
	items := []result.Item{
		result.Heading{Text: "stats  " + window},
		result.Text{Text: "\n"},
	}
	items = append(items, statsTable("models", modelHeaders, modelTable, modelRight)...)
	items = append(items, result.Text{Text: "\n"})
	items = append(items, statsTable("intents",
		[]string{"intent", "turns", "avg steps", "avg wall ms"},
		intentRows(rep.Intents),
		[]bool{false, true, true, true})...)
	items = append(items, result.Text{Text: "\n"})
	items = append(items, statsTable("totals",
		[]string{"sessions", "turns", "tokens"},
		[][]string{{
			strconv.Itoa(rep.Totals.Sessions),
			strconv.Itoa(rep.Totals.Turns),
			strconv.Itoa(rep.Totals.Tokens),
		}},
		[]bool{true, true, true})...)
	return items
}

// statsTable is one heading plus the aligned table under it.
func statsTable(title string, headers []string, rows [][]string, right []bool) []result.Item {
	columns := make([]result.Column, len(headers))
	for i, h := range headers {
		columns[i] = result.Column{Header: h, Style: result.StyleHeading}
		if i < len(right) && right[i] {
			columns[i].Align = result.AlignRight
		}
	}
	tableRows := make([][]result.Cell, len(rows))
	for i, row := range rows {
		cells := make([]result.Cell, len(row))
		for j, c := range row {
			style := result.StyleMuted
			if j < len(right) && right[j] {
				style = result.StyleMeta
			}
			cells[j] = result.Cell{Text: c, Style: style}
		}
		tableRows[i] = cells
	}
	return []result.Item{
		result.Heading{Text: title},
		result.Table{Columns: columns, Rows: tableRows},
	}
}

func statsSince(window string, now time.Time) (*time.Time, string, bool) {
	switch window {
	case "today":
		y, m, d := now.Date()
		t := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
		return &t, "today", true
	case "week":
		t := now.Add(-7 * 24 * time.Hour)
		return &t, "week", true
	case "all":
		return nil, "all", true
	default:
		return nil, "", false
	}
}

func renderStats(window string, rep store.UsageReport, costs []string) string {
	var b strings.Builder
	renderer := ui.NewResultRenderer(ui.ResultOptions{Out: &b, Plain: true})
	_ = renderer.Render(result.Result{Items: statsItems(window, rep, costs)})
	return b.String()
}

func modelsHaveThink(rows []store.ModelStat) bool {
	for _, r := range rows {
		if r.ReasoningTokens > 0 {
			return true
		}
	}
	return false
}

func modelRows(rows []store.ModelStat, think bool) [][]string {
	out := make([][]string, len(rows))
	for i, r := range rows {
		row := []string{
			r.Model,
			strconv.Itoa(r.Calls),
			strconv.Itoa(r.PromptTokens),
			strconv.Itoa(r.CompletionTokens),
		}
		if think {
			row = append(row, strconv.Itoa(r.ReasoningTokens))
		}
		row = append(row, fmtRate(r.TokPerSec), fmtMS(r.P50MS), fmtMS(r.P95MS))
		out[i] = row
	}
	return out
}

func intentRows(rows []store.IntentStat) [][]string {
	out := make([][]string, len(rows))
	for i, r := range rows {
		out[i] = []string{
			r.Intent,
			strconv.Itoa(r.Turns),
			strconv.FormatFloat(r.AvgSteps, 'f', 1, 64),
			fmtMS(r.AvgWallMS),
		}
	}
	return out
}

func fmtRate(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', 1, 64)
}

func fmtMS(v float64) string {
	return strconv.Itoa(int(math.Round(v)))
}

func padCell(s string, w int, right bool) string {
	n := theme.DisplayWidth(s)
	if n >= w {
		return s
	}
	pad := strings.Repeat(" ", w-n)
	if right {
		return pad + s
	}
	return s + pad
}
