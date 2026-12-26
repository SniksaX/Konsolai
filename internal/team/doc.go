// Package team is a proof for teams, planned for v1.2: a lead and workers that
// share one job. Nothing in Konsolai imports it yet, see docs/design/teams.md.
//
// The lead is an ordinary turn that works first and asks at the end. Its own
// sealed copy holds what is joined so far, so the one question at the end, the
// last check, undo, Stop and "Go on" are those of every turn. Each worker runs the
// same agent loop in a sealed copy of its own and asks nothing at the end: its
// files go to its branch in a private git repository, see repo.go. A join is tried
// in a third copy, with the project's checks, before the lead's copy gets it.
package team
