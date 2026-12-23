package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/diff"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

var askRestore = confirmRestoreAnyway

func shouldForceRestore(yes bool, ia interaction.Interactor, title string) (bool, error) {
	if yes {
		return false, nil
	}
	return askRestore(ia, title)
}

func runHistory(ctx context.Context, mem *memory.Guard, profile string) int {
	s := mem.Store()
	if s == nil {
		fmt.Fprintln(os.Stderr, noMemory)
		return 1
	}
	sessions, err := s.ListSessions(ctx, profile, 20)
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	for _, sess := range sessions {
		t := sess.LastActivity.Local().Format("2006-01-02 15:04")
		fmt.Printf("%s  %s  %s  %s  %s\n", t, sess.Mode, sess.Status, sess.Title, sess.CWD)
	}
	return 0
}

func runFacts(ctx context.Context, mem *memory.Guard, profile string, projectID *int64) int {
	s := mem.Store()
	if s == nil {
		fmt.Fprintln(os.Stderr, noMemory)
		return 1
	}
	user, proj, err := s.ListFacts(ctx, profile, projectID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	if len(user) == 0 && len(proj) == 0 {
		fmt.Println("no facts")
		return 0
	}
	if len(user) > 0 {
		fmt.Println("User facts:")
		for _, f := range user {
			fmt.Printf("  [%d] %s\n", f.ID, f.Fact)
		}
	}
	if len(proj) > 0 {
		fmt.Println("Project facts:")
		for _, f := range proj {
			fmt.Printf("  [%d] %s\n", f.ID, f.Fact)
		}
	}
	return 0
}

func runRemember(ctx context.Context, mem *memory.Guard, profile string, projectID *int64, fact, scope string) int {
	s := mem.Store()
	if s == nil {
		fmt.Fprintln(os.Stderr, noMemory)
		return 1
	}
	var err error
	if scope == "project" {
		if projectID == nil {
			fmt.Fprintln(os.Stderr, "konsolai: no git project here")
			return 1
		}
		_, err = s.AddProjectFact(ctx, *projectID, fact, nil)
	} else {
		_, err = s.AddUserFact(ctx, profile, fact, "explicit")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	fmt.Println("remembered")
	return 0
}

func runForget(ctx context.Context, mem *memory.Guard, scope string, id int64) int {
	s := mem.Store()
	if s == nil {
		fmt.Fprintln(os.Stderr, noMemory)
		return 1
	}
	if err := s.DeleteFact(ctx, scope, id); err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	fmt.Println("forgotten")
	return 0
}

func runPrune(ctx context.Context, mem *memory.Guard, retentionDays int) int {
	s := mem.Store()
	if s == nil {
		fmt.Fprintln(os.Stderr, noMemory)
		return 1
	}
	if err := s.PruneIfDue(ctx, retentionDays); err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	fmt.Println("pruned")
	return 0
}

func runUndo(ctx context.Context, mem *memory.Guard, projectID *int64, cwd string, yes bool, ia interaction.Interactor) int {
	s := mem.Store()
	if s == nil {
		fmt.Fprintln(os.Stderr, noMemory)
		return 1
	}
	rows, err := s.UndoCandidates(ctx, projectID, cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	if len(rows) == 0 {
		fmt.Println("nothing to undo")
		return 0
	}
	for _, r := range rows {
		fmt.Println(r.Path)
		if r.Diff != "" {
			fmt.Println(r.Diff)
		}
	}
	if !yes {
		ok, err := confirmUndo(ia)
		if err != nil {
			fmt.Fprintln(os.Stderr, "konsolai:", err)
			return 1
		}
		if !ok {
			return 3
		}
	}
	base := cwd
	if projectID != nil {
		base = repo.Root(cwd)
	}
	for _, r := range rows {
		state, err := undo.Check(base, r)
		switch {
		case err == nil && state == undo.Done:
			fmt.Printf("%s: already as it was before\n", r.Path)
		case r.UndoBlocked != "":
			fmt.Printf("%s: skipped (%s)\n", r.Path, r.UndoBlocked)
			continue
		case err != nil:
			fmt.Printf("%s: %v\n", r.Path, err)
			continue
		default:
			if state == undo.Changed {
				title, err := describeChanged(base, r)
				if err != nil {
					fmt.Printf("%s: %v\n", r.Path, err)
					continue
				}
				ok, err := shouldForceRestore(yes, ia, title)
				if err != nil {
					fmt.Fprintln(os.Stderr, "konsolai:", err)
					return 1
				}
				if !ok {
					fmt.Printf("%s: modified since, skipped\n", r.Path)
					continue
				}
			}
			if err := undo.Undo(base, r); err != nil {
				fmt.Printf("%s: %v\n", r.Path, err)
				continue
			}
		}
		if err := s.MarkReverted(ctx, r.ID); err != nil {
			fmt.Fprintln(os.Stderr, "konsolai:", err)
			return 1
		}
	}
	fmt.Println("undo covers files changed by tools and files kept from sandboxed commands; not .git, commits or commands run outside the sandbox")
	return 0
}

// describeChanged prints what is on disk instead of the recorded change and
// returns the question for it.
func describeChanged(base string, r store.FileChangeRow) (title string, err error) {
	if recorded, ok := undo.Folder(r); ok {
		now, err := undo.FolderNow(base, r)
		if err != nil {
			return "", err
		}
		fmt.Printf("%s: changed since: %d files now, %d recorded\n", r.Path, now, recorded)
		return "delete the folder and everything in it anyway?", nil
	}
	cur, err := undo.Current(base, r)
	if err != nil {
		return "", err
	}
	fmt.Println(diff.Unified(r.Path, string(cur), string(r.BeforeContent), 3))
	return "restore the file anyway?", nil
}

func confirmRestoreAnyway(ia interaction.Interactor, title string) (bool, error) {
	if ia != nil {
		ans, err := ia.Ask(context.Background(), interaction.Question{
			Kind:    interaction.UndoConfirm,
			Title:   title,
			Choices: []interaction.Choice{interaction.ChoiceYes, interaction.ChoiceNo},
			Default: interaction.ChoiceNo,
		})
		if err != nil {
			return false, err
		}
		return ans.Decision() == interaction.Approve, nil
	}
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false, err
	}
	defer f.Close()
	fmt.Fprint(f, title+" [r]estore [s]kip ")
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return false, sc.Err()
	}
	line := strings.ToLower(strings.TrimSpace(sc.Text()))
	return line == "r" || line == "restore", nil
}

func confirmUndo(ia interaction.Interactor) (bool, error) {
	if ia != nil {
		ans, err := ia.Ask(context.Background(), interaction.UndoConfirmQuestion("undo these files?"))
		if err != nil {
			return false, err
		}
		return ans.Decision() == interaction.Approve, nil
	}
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false, err
	}
	defer f.Close()
	fmt.Fprint(f, "undo these files? [y/n] ")
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return false, sc.Err()
	}
	line := strings.ToLower(strings.TrimSpace(sc.Text()))
	return line == "y" || line == "yes", nil
}
