package admission_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/controlkeys"
)

// different returns n names that all differ, each between pre and post.
func different(n int, pre, post string) string {
	var names strings.Builder
	for i := range n {
		names.WriteString(pre + "a" + strconv.FormatInt(int64(i), 36) + post)
	}
	return names.String()
}

// The time for an article grows with its size and no faster, whatever is in it: many
// different names as well as one again and again, filed or refused.
func TestHostileArticlesAreFiledInLittleTime(t *testing.T) {
	const limit = 1500 * time.Millisecond
	keys, _, err := controlkeys.Set{}.InstallDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	makeBuffer(t, dir, "large", 8<<20)
	const config = "buffers:\n  - {name: default, size: 1MiB}\n  - {name: large, size: 8MiB}\n" +
		"metabufs:\n  - {name: large, members: [large]}\nrules:\n  - {name: all, groups: '*', to: large}\n"
	if err := os.WriteFile(filepath.Join(dir, "storage.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTransferSiteWith(t, dir, articles.Options{}, discardDelivery{}, func(o *admission.Options) { o.Articles.MaxBytes = 2 << 20 })
	s.checkedBy(controlkeys.NewChecker(true, keys))

	// lines is how many lines of about 6 bytes fit, within the limit for a checkgroups.
	lines := func(size int) int { return min(size/6, checkgroups.DefaultMaxBodyLines) }
	const signed = signatureHeader + "Content-Type: text/plain\r\n"
	n := 0
	for _, test := range []struct {
		name string
		// article returns the groups, the header and the body for a size.
		article func(size int) (newsgroups, header, body string)
	}{
		{"different groups", func(size int) (string, string, string) {
			return transferGroup + different(size/5, ",", ""), "", ""
		}},
		{"one group again and again", func(size int) (string, string, string) {
			return strings.Repeat(transferGroup+",", size/len(transferGroup+",")) + transferGroup, "", ""
		}},
		{"a long field in an article with a bad date", func(size int) (string, string, string) {
			return transferGroup, "Injection-Date: x\r\nX-Long: x\r\n" + strings.Repeat(" x\r\n", size/4), ""
		}},
		{"checkgroups that lists hierarchies", func(size int) (string, string, string) {
			return transferGroup, "Control: checkgroups\r\n", different(lines(size), "", "\r\n")
		}},
		{"signed checkgroups that lists hierarchies", func(size int) (string, string, string) {
			return "not.carried", "Control: checkgroups\r\n" + signed, different(lines(size), "", "\r\n")
		}},
		{"checkgroups for many hierarchies", func(size int) (string, string, string) {
			return transferGroup, "Control: checkgroups" + different(size/14, "\r\n ", "") + "\r\n", different(lines(size/3), "b.", "\r\n")
		}},
		{"checkgroups for as many hierarchies as there may be", func(size int) (string, string, string) {
			return transferGroup, "Control: checkgroups" + different(checkgroups.MaxHierarchies, "\r\n ", "") + "\r\n",
				different(min(size/12, checkgroups.DefaultMaxBodyLines), "azz.b", "\r\n")
		}},
		{"signed checkgroups with many exclusions", func(size int) (string, string, string) {
			return "not.carried", "Control: checkgroups" + different(size/40, "\r\n de.", "") + different(size/40, "\r\n !de.b", "") + "\r\n" + signed,
				different(lines(size/4), "de.c.", "\r\n")
		}},
		{"checkgroups for a hierarchy with many levels", func(size int) (string, string, string) {
			deep := strings.Repeat("a.", size/6)
			return transferGroup, "Control: checkgroups " + deep + "b !" + deep + "c\r\n", deep + "b\r\n"
		}},
	} {
		for _, size := range []int{120 << 10, 1 << 20} {
			t.Run(fmt.Sprintf("%s, %d KiB", test.name, size>>10), func(t *testing.T) {
				n++
				id := fmt.Sprintf("<hostile-%d@example.net>", n)
				newsgroups, header, body := test.article(size)
				raw := strings.Replace(transferArticle(newsgroups, id, s.date("Date", 0)+header), "\r\nbody\r\n", "\r\n"+body, 1)
				start := time.Now()
				got, err := s.fileRaw(id, raw)
				took := time.Since(start)
				t.Logf("%d bytes took %v: %v, %v", len(raw), took, got, err)
				if took > limit {
					t.Errorf("%d bytes took %v", len(raw), took)
				}
			})
		}
	}
}
