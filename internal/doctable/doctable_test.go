package doctable

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadSplitsCellsAndSkipsCodeBlocks(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "doc.md")
	doc := "# Title\n\n## Part\n\n| A | B |\n|---|---|\n| `x \\| y` | two |\n\n```text\n| not | a table |\n```\n\n| C |\n|:-:|\n| three |\n"
	if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	tables, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Table{
		{Heading: "Part", Header: []string{"A", "B"}, Rows: []Row{{Line: 7, Cells: []string{"`x | y`", "two"}}}},
		{Heading: "Part", Header: []string{"C"}, Rows: []Row{{Line: 15, Cells: []string{"three"}}}},
	}
	if !reflect.DeepEqual(tables, want) {
		t.Fatalf("tables = %+v; want %+v", tables, want)
	}
	if got := Code(tables[0].Rows[0].Cells[0] + " and `z`"); !reflect.DeepEqual(got, []string{"x | y", "z"}) {
		t.Errorf("code spans = %q", got)
	}
}

func TestReadRefusesARowWithTheWrongNumberOfCells(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte("| A | B |\n|---|---|\n| one |\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Fatal("a row with one cell under a two-cell header was accepted")
	}
}
