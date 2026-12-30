package metrichistory

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// full makes a history with all its minutes and hours for a number of series, and
// returns their names.
func full(t testing.TB, series int) (*History, []string) {
	t.Helper()
	now := noon.Add(30 * time.Second)
	h := newHistory(Options{Path: filepath.Join(t.TempDir(), Filename), Now: func() time.Time { return now }})
	t.Cleanup(h.close)
	if err := h.open(t.Context()); err != nil {
		t.Fatal(err)
	}
	var names []string
	var readings []value
	for i := range series {
		peer := fmt.Sprintf("news%d.example.net", i/9)
		name := fmt.Sprintf(`gonn_outbound_round_trip_seconds{peer=%q,command="%d"}`, peer, i%9)
		names = append(names, name)
		readings = append(readings, value{Reading{Name: name, Peer: peer, Kind: Rate}, 1 / float64(i+3)})
	}
	if err := h.write(t.Context(), now, readings); err != nil {
		t.Fatal(err)
	}
	err := transact(t.Context(), h.db, func(tx *sql.Tx) error {
		for table, c := range map[string]struct{ last, kept int64 }{
			"minutes": {now.Unix() / 60, minutesKept}, "hours": {now.Unix() / 3600, hoursKept},
		} {
			_, err := tx.Exec(`WITH RECURSIVE n (i) AS (SELECT ? UNION ALL SELECT i + 1 FROM n WHERE i < ?)
				INSERT OR IGNORE INTO `+table+` SELECT i, (SELECT data FROM minutes WHERE at = ?) FROM n`,
				c.last-c.kept+1, c.last, now.Unix()/60)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return h, names
}

// The history of a site with 20 peers is as large as ADR 0004 says, and a page can
// have the 90 days of 50 series at once.
func TestNinetyDays(t *testing.T) {
	h, names := full(t, 200)
	began := time.Now()
	answer, err := h.Read(t.Context(), Query{Series: names[:50], From: noon.Add(-90 * 24 * time.Hour), To: noon, Step: 2 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(began)
	for _, line := range answer.Lines {
		if n := len(line.Points); n != 90*12+1 && n != 90*12 {
			t.Fatalf("%s has %d points", line.Name, n)
		}
	}
	h.close() // Which writes the log into the file.
	info, err := os.Stat(h.options.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes, read in %s", info.Size(), took)
	if info.Size() > 20<<20 {
		t.Errorf("the file has %d bytes, more than 20 MiB", info.Size())
	}
}

func BenchmarkHistory(b *testing.B) {
	for _, series := range []int{200, 1000} {
		h, names := full(b, series)
		if info, err := os.Stat(h.options.Path); err == nil {
			b.Logf("%d series: %d bytes and a log", series, info.Size())
		}
		for name, q := range map[string]Query{
			"90 days":  {Series: names[:50], From: noon.Add(-90 * 24 * time.Hour), To: noon, Step: 2 * time.Hour},
			"48 hours": {Series: names[:50], From: noon.Add(-48 * time.Hour), To: noon, Step: 2 * time.Minute},
		} {
			b.Run(fmt.Sprintf("%d series/%s", series, name), func(b *testing.B) {
				for b.Loop() {
					if _, err := h.Read(b.Context(), q); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
		// An hour that is full, where a sample costs the most.
		var values []value
		for _, name := range names {
			values = append(values, value{Reading{Name: name, Kind: Rate}, 1})
		}
		b.Run(fmt.Sprintf("%d series/sample", series), func(b *testing.B) {
			for b.Loop() {
				if err := h.write(b.Context(), noon.Add(-30*time.Second), values); err != nil {
					b.Fatal(err)
				}
			}
		})
		h.close()
		if info, err := os.Stat(h.options.Path); err == nil {
			b.Logf("%d series: %d bytes", series, info.Size())
		}
	}
}
