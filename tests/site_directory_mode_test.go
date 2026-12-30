package tests

import (
	"os"
	"strings"
	"testing"
)

// gonn warns at the start if its group or others can write to the site directory.
// They could replace site.yaml there.
func TestASiteDirectoryThatOthersCanWriteToIsWarnedAbout(t *testing.T) {
	t.Parallel()
	const warning = "WARN others can write to the site directory"
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	s := &syncRoundSite{t: t, binary: binary, site: site}
	t.Cleanup(s.stop)
	for _, start := range []struct {
		mode os.FileMode
		want string // the end of the warning, or empty
	}{
		{0o755, ""},
		{0o775, " directory=" + site + " mode=0775"},
		{0o702, " directory=" + site + " mode=0702"},
	} {
		if err := os.Chmod(site, start.mode); err != nil {
			t.Fatal(err)
		}
		s.start()
		s.stop()
		lines := matchingLines(s.log, warning)
		if start.want == "" && len(lines) != 0 || start.want != "" && (len(lines) != 1 || !strings.HasSuffix(lines[0], warning+start.want)) {
			t.Errorf("with mode %04o the log has %q; want the end %q", start.mode, lines, start.want)
		}
	}
}
