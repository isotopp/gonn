package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gonn/internal/metadata"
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

// A filled database is the one the store itself would have made by filing
// the same entries: the same schema and the same rows.
func TestFillSQLiteMatchesTheStore(t *testing.T) {
	ctx := t.Context()
	entries := slices.Collect(history(3000, testWindow, time.Now()))

	filed := filepath.Join(t.TempDir(), metadata.Filename)
	store, err := metadata.Open(ctx, filed)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := store.Remember(ctx, metadata.History{MessageID: e.messageID, PostedAt: e.posted, ArrivedAt: e.arrived}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	filled := filepath.Join(t.TempDir(), metadata.Filename)
	store, err = metadata.Open(ctx, filled)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fillSQLite(ctx, filled, slices.Values(entries)); err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{
		"PRAGMA journal_mode", "PRAGMA user_version", "PRAGMA page_size",
		"SELECT name || ': ' || COALESCE(sql, '') FROM sqlite_schema ORDER BY name",
		"SELECT id || ' ' || message_id || ' ' || posted_at || ' ' || posted_ns || ' ' || arrived_at || ' ' || arrived_ns FROM history ORDER BY id",
	} {
		want, got := queryStrings(t, filed, query), queryStrings(t, filled, query)
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%s: %d rows differ from the %d of the store", query, len(got), len(want))
		}
	}
	if got := queryStrings(t, filled, "PRAGMA integrity_check"); !slices.Equal(got, []string{"ok"}) {
		t.Errorf("integrity check: %v", got)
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
