package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/metadata"
)

const testWindow = 90 * 24 * time.Hour

func TestHistoryIsSpreadOverTheWindow(t *testing.T) {
	end := time.Now()
	entries := slices.Collect(history(1000, testWindow, end))
	if len(entries) != 1000 {
		t.Fatalf("%d entries, want 1000", len(entries))
	}
	ids := map[string]bool{}
	weeks := map[int]int{}
	previous := end.Add(-testWindow)
	for _, e := range entries {
		ids[e.messageID] = true
		weeks[int(end.Sub(e.arrived)/(7*24*time.Hour))]++
		if e.arrived.Before(previous) || e.arrived.After(end) {
			t.Fatalf("arrival %v is not between %v and %v", e.arrived, previous, end)
		}
		if e.posted.After(e.arrived) || e.posted.Before(end.Add(-testWindow)) {
			t.Fatalf("posted %v, arrived %v: want a date inside the window, before the arrival", e.posted, e.arrived)
		}
		previous = e.arrived
	}
	if len(ids) != 1000 {
		t.Errorf("%d different Message-IDs, want 1000", len(ids))
	}
	// 1,000 entries over 90 days are about 78 a week; the thirteenth week
	// back is six days long.
	for week := range 13 {
		if n := weeks[week]; n < 60 || n > 80 {
			t.Errorf("%d entries arrived in week %d before the end, want 60 to 80", n, week)
		}
	}
}

// The store of revision 6f5e521 keeps its schema and settings, and has every
// entry in the order of arrival. tests/load-compare.sh measures that revision.
func TestFillTheOldDatabase(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	entries := slices.Collect(history(3000, testWindow, time.Now()))
	schema, err := os.ReadFile(filepath.Join("..", "testdata", "metadata-14.sql"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "metadata.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{string(schema), "PRAGMA journal_mode = WAL"} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	settings := []string{
		"PRAGMA journal_mode", "PRAGMA user_version", "PRAGMA page_size",
		"SELECT name || ': ' || COALESCE(sql, '') FROM sqlite_schema ORDER BY name",
	}
	var before [][]string
	for _, query := range settings {
		before = append(before, queryStrings(t, path, query))
	}

	if err := fillHistory(ctx, dir, slices.Values(entries)); err != nil {
		t.Fatal(err)
	}
	for i, query := range settings {
		if got := queryStrings(t, path, query); len(got) == 0 || !slices.Equal(got, before[i]) {
			t.Errorf("%s: %v, and %v before", query, got, before[i])
		}
	}
	var want []string
	for i, e := range entries {
		want = append(want, fmt.Sprintf("%d %s %d %d %d %d", i+1, e.messageID,
			e.posted.Unix(), e.posted.Nanosecond(), e.arrived.Unix(), e.arrived.Nanosecond()))
	}
	got := queryStrings(t, path,
		"SELECT id || ' ' || message_id || ' ' || posted_at || ' ' || posted_ns || ' ' || arrived_at || ' ' || arrived_ns FROM history ORDER BY id")
	if !slices.Equal(got, want) {
		t.Errorf("history has %d rows that differ from the %d entries", len(got), len(want))
	}
	if got := queryStrings(t, path, "PRAGMA integrity_check"); !slices.Equal(got, []string{"ok"}) {
		t.Errorf("integrity check: %v", got)
	}
}

// The article store is filled rather than the metadata database next to it,
// and has every entry in the week of its arrival.
func TestFillArticles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	end := time.Now()
	entries := slices.Collect(history(3000, testWindow, end))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, metadata.Filename), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() *articles.Store {
		t.Helper()
		store, err := articles.Open(ctx, filepath.Join(dir, articles.Dirname), articles.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	if err := open().Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := fillHistory(ctx, dir, slices.Values(entries)); err != nil {
		t.Fatal(err)
	}
	store := open()
	defer store.Close(ctx)
	if store.Changed() {
		t.Error("the filled store has changes that are not synced")
	}
	cutoff := end.Add(-testWindow / 2)
	if _, err := store.PruneHistory(ctx, cutoff); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		known, err := store.Known(ctx, e.messageID)
		if err != nil {
			t.Fatal(err)
		}
		switch kept := e.arrived.After(cutoff); {
		case kept && !known:
			t.Fatalf("%s, which arrived at %v, is unknown", e.messageID, e.arrived)
		case known && e.arrived.Before(cutoff.AddDate(0, 0, -8)):
			t.Fatalf("%s, which arrived at %v, is not in the week of its arrival", e.messageID, e.arrived)
		}
	}
}

func queryStrings(t *testing.T, path, query string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var value any
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		result = append(result, fmt.Sprint(value))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFillHistoryNeedsAStore(t *testing.T) {
	if err := fillHistory(t.Context(), t.TempDir(), history(1, testWindow, time.Now())); err == nil {
		t.Error("filled a directory without an article store")
	}
}
