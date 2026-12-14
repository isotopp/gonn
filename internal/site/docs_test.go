package site

import (
	"strconv"
	"strings"
	"testing"

	"gonn/internal/doctable"
)

// The reference docs that TestTheReferenceDocsListEverySetting checks
// against the settings table.
const (
	environmentDoc = "../../docs/reference/environment.md"
	siteYAMLDoc    = "../../docs/reference/site-yaml.md"
)

// What TestTheReferenceDocsListEverySetting reads, in tables only (see
// doctable); headings and prose are not read:
//
//   - environment.md: every table with the columns "Variable",
//     "Key and flag" and "Change", and "Default" where the table has it
//     (the site configuration's table has none; site-yaml.md gives those
//     defaults). The first code span of Variable is the variable, of
//     "Key and flag" the key. Tables without "Key and flag", such as the
//     one for GONN_SITE, are not read.
//   - site-yaml.md: every table with the columns "Key", "Default" and
//     "Change". The first code span of Key is the key. The paths.* keys
//     are skipped: they have no variable or flag and are not in the table.
//
// Each setting has one row in each doc, and each row names a setting.
// Change is "restart" for a setting that only a start applies (Reload
// false), else "live" (config set and reload apply it), except for the
// keys in reloadOnly. Default is the setting's Default in one code span,
// such as `64MiB`. A setting with no Default has words there, such as
// "none" or "CPU count", or the setting it follows, such as
// `GONN_THREADS`, but not a value of its own.
//
// For a setting of the site configuration Default is the value gonn init
// writes. For transit.enabled, the four listener addresses,
// management.address, metrics.address and the tls files, a key left out of
// site.yaml means false, none or an error instead; site-yaml.md says so in
// prose, which this test does not read.

// reloadOnly lists the settings that config set takes but the docs mark
// "reload": the certificate and its key must change together, so they are
// edited in the file and applied with gonn reload.
var reloadOnly = map[string]bool{"tls.certificate": true, "tls.key": true}

func docChange(setting Setting) string {
	switch {
	case !setting.Reload:
		return "restart"
	case reloadOnly[setting.Key]:
		return "reload"
	}
	return "live"
}

func checkDocDefault(t *testing.T, where string, setting Setting, cell string) {
	t.Helper()
	spans := doctable.Code(cell)
	if setting.Default == "" {
		if cell == "" {
			t.Errorf("%s: %s has an empty Default cell", where, setting.Key)
		} else if len(spans) == 1 && cell == "`"+spans[0]+"`" {
			if _, err := setting.parse(setting.Key, spans[0]); err == nil {
				t.Errorf("%s: %s has the Default %s; the table has none", where, setting.Key, cell)
			}
		}
		return
	}
	if want := "`" + setting.Default + "`"; cell != want {
		t.Errorf("%s: %s has the Default %q; want %s", where, setting.Key, cell, want)
	}
}

// docRow is a row of a reference doc that names a setting.
type docRow struct {
	where                  string
	variable, change, dflt string
	hasDefault             bool
}

// settingRows reads the rows of doc's tables that have the columns key,
// "Change" and optionally "Default", and variable when it is not empty.
func settingRows(t *testing.T, doc, key, variable string) map[string][]docRow {
	t.Helper()
	tables, err := doctable.Read(doc)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]docRow{}
	for _, table := range tables {
		keyColumn, changeColumn := table.Column(key), table.Column("Change")
		variableColumn, defaultColumn := table.Column(variable), table.Column("Default")
		if keyColumn < 0 || changeColumn < 0 || (variable != "" && variableColumn < 0) {
			continue
		}
		for _, row := range table.Rows {
			where := doc + ":" + strconv.Itoa(row.Line)
			spans := doctable.Code(row.Cells[keyColumn])
			if len(spans) == 0 {
				t.Errorf("%s: no key in the %s column", where, key)
				continue
			}
			r := docRow{where: where, change: row.Cells[changeColumn]}
			if variable != "" {
				if v := doctable.Code(row.Cells[variableColumn]); len(v) > 0 {
					r.variable = v[0]
				}
			}
			if defaultColumn >= 0 {
				r.dflt, r.hasDefault = row.Cells[defaultColumn], true
			}
			rows[spans[0]] = append(rows[spans[0]], r)
		}
	}
	return rows
}

// environment.md and site-yaml.md list every setting of the table once,
// with its variable, default and change rule, and no setting that is not
// in the table.
func TestTheReferenceDocsListEverySetting(t *testing.T) {
	t.Parallel()
	for _, doc := range []struct {
		path, key, variable string
		skip                string
	}{
		{environmentDoc, "Key and flag", "Variable", ""},
		{siteYAMLDoc, "Key", "", "paths."},
	} {
		rows := settingRows(t, doc.path, doc.key, doc.variable)
		for _, setting := range Settings() {
			found := rows[setting.Key]
			delete(rows, setting.Key)
			if len(found) != 1 {
				t.Errorf("%s: %s has %d rows; want 1", doc.path, setting.Key, len(found))
				continue
			}
			row := found[0]
			if doc.variable != "" && row.variable != setting.Env {
				t.Errorf("%s: %s has the variable %q; want %s", row.where, setting.Key, row.variable, setting.Env)
			}
			if want := docChange(setting); row.change != want {
				t.Errorf("%s: %s has the change %q; want %s", row.where, setting.Key, row.change, want)
			}
			if row.hasDefault {
				checkDocDefault(t, row.where, setting, row.dflt)
			} else if doc.path == siteYAMLDoc {
				t.Errorf("%s: %s has no Default column", row.where, setting.Key)
			}
		}
		for key, extra := range rows {
			if doc.skip != "" && strings.HasPrefix(key, doc.skip) {
				continue
			}
			t.Errorf("%s: %s is not a setting of the table", extra[0].where, key)
		}
	}
	if t.Failed() {
		t.Log("the comment above reloadOnly in docs_test.go says what this test reads of the docs")
	}
}
