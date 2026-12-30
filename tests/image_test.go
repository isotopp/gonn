package tests

import (
	"archive/tar"
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// imageStopLimit is the number of seconds that the handbook gives gonn to
// stop. Podman kills a container that takes longer, which shows in its exit
// code.
const imageStopLimit = "60"

// TestImage runs a site from the container image that GONN_TEST_IMAGE names:
// it makes the site on two empty mounts, posts an article, stops, and reads
// the article from a second container on the same mounts. All data is on the
// mount of the storage directory, and none among the settings in /etc/gonn.
// It also has the image's GnuPG check a control message.
// `make image-test` runs it.
//
// On Linux the mounts are directories below TMPDIR, which need a little over
// 1.25 GiB. On macOS they are volumes inside Podman's machine: gonn cannot start
// on a directory of the Mac, since the file sharing refuses to change the
// mode of the control socket.
func TestImage(t *testing.T) {
	t.Parallel()
	image := os.Getenv("GONN_TEST_IMAGE")
	if image == "" {
		t.Skip("set GONN_TEST_IMAGE to run the test of the container image")
	}
	s := newImageSite(t, image)
	s.checkImage()
	s.checkGnuPG()
	s.init()

	s.start()
	s.checkReadOnly()
	s.gonn("", "group", "add", "local.carried")
	s.gonn("fixture-reader\n", "reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", "-")
	// The listeners come from the environment; these two come from site.yaml.
	s.gonn("", "config", "set", "path-identity", "image.example.net")
	s.gonn("", "config", "set", "reader.enabled", "true")
	s.gonn("", "config", "set", "web.readers", "true")
	s.gonn("", "config", "set", "web.enabled", "true")
	// Nothing listens at the peer's address, so its queue keeps the article.
	s.gonn("fixture-outbound\n", "peer", "outbound", "set", "down", "127.0.0.1:9", "remote-login", "--password-file", "-")
	s.gonn("", "peer", "subscription", "limit", "down", "*")
	s.gonn("", "peer", "subscription", "request", "down", "*")

	conn, read := s.reader()
	browseResponse(t, conn, read, "POST", "340")
	sendIHAVEBody(t, conn, read, "From: Reader <reader@example.net>\r\nNewsgroups: local.carried\r\n"+
		"Subject: From the image\r\n\r\nkept on the mounts\r\n", 240)
	conn.Close()
	posted := s.article()
	if !slices.Contains(posted, "kept on the mounts") {
		t.Errorf("the article lacks its body: %q", posted)
	}
	// gonn made the Message-ID, with the name that config set gave the site.
	if !slices.ContainsFunc(posted, func(line string) bool {
		return strings.HasPrefix(line, "Message-ID: ") && strings.HasSuffix(line, "@image.example.net>")
	}) {
		t.Errorf("config set path-identity had no effect on the article: %q", posted)
	}
	s.webLogin()
	s.checkData()
	s.stop()

	s.start()
	if status := s.gonn("", "peer", "status", "down"); !strings.Contains(status, "outbound queue: 1 waiting") {
		t.Errorf("the second container lacks the queued article:\n%s", status)
	}
	if again := s.article(); !slices.Equal(again, posted) {
		t.Errorf("the second container has the article as\n%q\nwant\n%q", again, posted)
	}
	s.stop()
	s.checkOwners()
}

// imageSite is a site that containers of one image run, one after the other.
type imageSite struct {
	t     *testing.T
	image string
	// userns maps the image's user to the one who runs the test.
	userns string
	// etc and spool are mounted at /etc/gonn and /var/spool/news: directories
	// of the host, or volumes on macOS.
	etc, spool string
	// untouched is what podman diff says of a container that wrote nothing:
	// Podman itself adds to /etc when it makes one.
	untouched string
	// container is the running container, empty for none.
	container string
}

func newImageSite(t *testing.T, image string) *imageSite {
	t.Helper()
	s := &imageSite{t: t, image: image}
	uid, gid, _ := strings.Cut(s.inspect("{{.Config.User}}"), ":")
	if uid == "" || uid == "0" || gid == "" || gid == "0" {
		t.Fatalf("the image runs as %q:%q; want the numbers of a user and a group that are not root", uid, gid)
	}
	s.userns = "keep-id:uid=" + uid + ",gid=" + gid
	if runtime.GOOS == "darwin" {
		name := "gonn-image-test-" + time.Now().Format("20060102150405.000000")
		s.etc, s.spool = name+"-etc", name+"-spool"
		for _, volume := range []string{s.etc, s.spool} {
			s.podman("", "volume", "create", volume)
			t.Cleanup(func() { s.podman("", "volume", "rm", volume) })
		}
	} else {
		base := t.TempDir()
		s.etc, s.spool = filepath.Join(base, "etc"), filepath.Join(base, "spool")
		for _, dir := range []string{s.etc, s.spool} {
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(func() {
		if s.container != "" {
			t.Logf("log of the container:\n%s", s.podman("", "logs", s.container))
			s.podman("", "rm", "--force", "--time", "0", s.container)
		}
	})
	return s
}

// podman runs a podman command and returns its output, standard error
// included.
func (s *imageSite) podman(stdin string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command("podman", args...)
	cmd.Stdin = strings.NewReader(stdin)
	output, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("podman %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

// run runs a container to its end and returns its output. The site's mounts
// are all it can write, without even Podman's usual tmpfs on /tmp and others.
func (s *imageSite) run(options []string, command ...string) string {
	s.t.Helper()
	return s.podman("", slices.Concat([]string{"run", "--userns", s.userns, "--read-only", "--read-only-tmpfs=false",
		"--volume", s.etc + ":/etc/gonn:Z", "--volume", s.spool + ":/var/spool/news:Z"}, options, []string{s.image}, command)...)
}

// shell runs a script in a container with the site's mounts.
func (s *imageSite) shell(script string) string {
	s.t.Helper()
	return s.run([]string{"--rm", "--entrypoint", "sh"}, "-ec", script)
}

// gonn runs a gonn command in the running container.
func (s *imageSite) gonn(stdin string, args ...string) string {
	s.t.Helper()
	return s.podman(stdin, append([]string{"exec", "--interactive", s.container, "gonn"}, args...)...)
}

func (s *imageSite) inspect(format string) string {
	s.t.Helper()
	return strings.TrimSpace(s.podman("", "image", "inspect", "--format", format, s.image))
}

// checkImage checks what the image says of itself.
func (s *imageSite) checkImage() {
	s.t.Helper()
	label := func(name string) string {
		return s.inspect(`{{index .Config.Labels "org.opencontainers.image.` + name + `"}}`)
	}
	name := fmt.Sprintf("gonn-image-test-%d", time.Now().UnixNano())
	version := s.run([]string{"--name", name}, "version")
	s.untouched = s.podman("", "diff", name)
	s.podman("", "rm", name)
	if want := "gonn " + label("version") + "\ncommit " + label("revision") + "\n"; !strings.HasPrefix(version, want) {
		s.t.Errorf("gonn version prints %q; the labels of the image say %q", version, want)
	}
	for _, name := range []string{"source", "licenses"} {
		if label(name) == "" {
			s.t.Errorf("the image has no label for %s", name)
		}
	}
	var settings []string
	for entry := range strings.SplitSeq(s.inspect(`{{join .Config.Env "\n"}}`), "\n") {
		if strings.HasPrefix(entry, "GONN_") {
			settings = append(settings, entry)
		}
	}
	// Any other variable would beat site.yaml.
	if !slices.Equal(settings, []string{"GONN_SITE=/etc/gonn/site"}) {
		s.t.Errorf("the image sets %q; want only GONN_SITE=/etc/gonn/site", settings)
	}
}

// checkGnuPG has the image's GnuPG 1.4 check a real message of de.*, signed
// with a key of PGP 2 and with MD5, and the same message with a change. The
// container has no network.
func (s *imageSite) checkGnuPG() {
	s.t.Helper()
	const testdata = "../internal/pgpcontrol/testdata"
	var files bytes.Buffer
	archive := tar.NewWriter(&files)
	add := func(name string, content []byte) {
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(content))}); err != nil {
			s.t.Fatal(err)
		}
		if _, err := archive.Write(content); err != nil {
			s.t.Fatal(err)
		}
	}
	for _, name := range []string{"de.asc", "de-rmgroup.sig", "de-rmgroup.signed"} {
		content, err := os.ReadFile(filepath.Join(testdata, name))
		if err != nil {
			s.t.Fatal(err)
		}
		add(name, content)
		if name == "de-rmgroup.signed" {
			altered := bytes.Replace(content, []byte("35:2 votes"), []byte("35:3 votes"), 1)
			if bytes.Equal(altered, content) {
				s.t.Fatal("the message lacks the text to alter")
			}
			add("altered.signed", altered)
		}
	}
	if err := archive.Close(); err != nil {
		s.t.Fatal(err)
	}
	// Only the status lines go to standard output, which the script keeps.
	const script = `cd /tmp
tar -x
mkdir -m 700 home
gpg="gpg1 --homedir home --no-options --batch --no-tty --trust-model always --allow-weak-digest-algos"
$gpg --allow-non-selfsigned-uid --import de.asc 2>log || { cat log; exit 1; }
for text in de-rmgroup.signed altered.signed; do
	$gpg --status-fd 1 --verify de-rmgroup.sig $text >status 2>log && code=0 || code=$?
	echo "$text: exit code $code"
	grep -o -E '(VALIDSIG [0-9A-F]+|BADSIG|ERRSIG)' status || cat status log
done`
	got := s.podman(files.String(), "run", "--rm", "--interactive", "--network", "none", "--userns", s.userns,
		"--read-only", "--read-only-tmpfs=false", "--tmpfs", "/tmp:rw,mode=1777", "--entrypoint", "sh", s.image, "-ec", script)
	want := "de-rmgroup.signed: exit code 0\nVALIDSIG 5BB05288BF55194F667DC2AE16262825\n" +
		"altered.signed: exit code 1\nBADSIG\n"
	if got != want {
		s.t.Errorf("GnuPG in the image says\n%swant\n%s", got, want)
	}
}

// init makes the site, with its storage on the other mount. A first one, in
// an /etc/gonn much smaller than a buffer, shows that init needs no room there.
func (s *imageSite) init() {
	s.t.Helper()
	const storage = "/var/spool/news/gonn"
	s.podman("", "run", "--rm", "--userns", s.userns, "--read-only", "--read-only-tmpfs=false",
		"--mount", "type=tmpfs,destination=/etc/gonn,tmpfs-size=4m,tmpfs-mode=1777", "--volume", s.spool+":/var/spool/news:Z",
		s.image, "init", "--storage", storage)
	s.shell("rm -r " + storage)
	s.run([]string{"--rm"}, "init", "--storage", storage)
}

// webLogin logs the reader in to the web newsreader, which makes their
// database.
func (s *imageSite) webLogin() {
	s.t.Helper()
	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: transitTestCertificate(s.t, s.certificate()), DisableKeepAlives: true},
		Timeout:   daemonGuard(),
	}
	address := strings.TrimSpace(s.podman("", "port", s.container, "8443"))
	resp, err := client.Post("https://"+address+"/readers/api/v1/session", "application/json",
		strings.NewReader(`{"username":"reader-fixture","password":"fixture-reader"}`))
	if err != nil {
		s.t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.t.Fatalf("web login: %s", resp.Status)
	}
}

// checkData checks that the buffers, the stores, the queue and the reader's
// database are in the storage directory, and no data is in /etc/gonn.
func (s *imageSite) checkData() {
	s.t.Helper()
	// podman exec, since a second container would take SELinux's label.
	script := `find /etc/gonn -name '*.sqlite*' -o -name '*.cycbuff*' -o -name '*.pebble' -o -type f -size +1024k
cd /var/spool/news/gonn
ls -d default.cycbuff junk.cycbuff spam.cycbuff articles.pebble metadata.sqlite queues/down
ls users | grep -c '^[0-9a-f]*\.sqlite$'`
	got := s.podman("", "exec", s.container, "sh", "-ec", script)
	if want := "articles.pebble\ndefault.cycbuff\njunk.cycbuff\nmetadata.sqlite\nqueues/down\nspam.cycbuff\n1\n"; got != want {
		s.t.Errorf("data in /etc/gonn, and in the storage directory:\n%swant none, and\n%s", got, want)
	}
}

// start starts a new container with the image's own command, waits until
// gonn is ready, and checks that TZ set its time zone.
func (s *imageSite) start() {
	s.t.Helper()
	// Nepal is 5:45 ahead of UTC, which no default can match by chance.
	zone, err := time.LoadLocation("Asia/Kathmandu")
	if err != nil {
		s.t.Fatal(err)
	}
	begin := time.Now()
	// The last line is the ID; a warning of Podman may come before it.
	lines := strings.Fields(s.run([]string{"--detach",
		"--env", "TZ=" + zone.String(),
		"--env", "GONN_NNTP_IMPLICIT_TLS=[::]:1563", "--env", "GONN_NNTP_STARTTLS=[::]:1119",
		"--env", "GONN_WEB_ADDRESS=[::]:8443",
		"--publish", "127.0.0.1::1563", "--publish", "127.0.0.1::8443"}))
	s.container = lines[len(lines)-1]
	var log string
	waitUntil(s.t, "gonn ready", func() (bool, any) {
		running := s.podman("", "inspect", "--format", "{{.State.Running}}", s.container)
		log = s.podman("", "logs", s.container)
		ready := strings.Contains(log, "gonn ready\n")
		if !ready && running != "true\n" {
			s.t.Fatal("gonn ended before it was ready")
		}
		return ready, log
	})
	const stamp = "2006/01/02 15:04:05"
	var logged time.Time
	for line := range strings.SplitSeq(log, "\n") {
		if at, err := time.ParseInLocation(stamp, line[:min(len(line), len(stamp))], zone); err == nil {
			logged = at
			break
		}
	}
	// The clock of Podman's machine on macOS can be a little off.
	if off := logged.Sub(begin).Abs(); off > 5*time.Minute {
		s.t.Errorf("by the zone in TZ, the log is %s off:\n%s", off, log)
	}
}

// certificate copies the site's certificate to a site directory here, where
// the helpers for the clients want it.
func (s *imageSite) certificate() string {
	s.t.Helper()
	local := s.t.TempDir()
	cert := s.podman("", "exec", s.container, "cat", "/etc/gonn/site/tls/cert.pem")
	if err := os.Mkdir(filepath.Join(local, "tls"), 0700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "tls", "cert.pem"), []byte(cert), 0600); err != nil {
		s.t.Fatal(err)
	}
	return local
}

// reader connects to the published port, switches to reader mode and logs
// in.
func (s *imageSite) reader() (net.Conn, *bufio.Reader) {
	s.t.Helper()
	address := strings.TrimSpace(s.podman("", "port", s.container, "1563"))
	conn, read := connectReaderFixture(s.t, s.certificate(), address, false)
	readerFixtureAuth(s.t, conn, read, "reader-fixture", "fixture-reader", 281)
	return conn, read
}

// article connects as the reader and returns the group's only article.
func (s *imageSite) article() []string {
	s.t.Helper()
	conn, read := s.reader()
	defer conn.Close()
	browseResponse(s.t, conn, read, "GROUP local.carried", "211 1 1 1 local.carried")
	return browseLines(s.t, conn, read, "ARTICLE 1", "220")
}

// stop stops the container, and checks that gonn ended by itself and wrote
// nothing outside the mounts.
func (s *imageSite) stop() {
	s.t.Helper()
	begin := time.Now()
	s.podman("", "stop", "--time", imageStopLimit, s.container)
	s.t.Logf("podman stop took %s", time.Since(begin).Round(time.Millisecond))
	if code := strings.TrimSpace(s.podman("", "inspect", "--format", "{{.State.ExitCode}}", s.container)); code != "0" {
		s.t.Errorf("gonn ended with exit code %s; want 0", code)
	}
	if diff := s.podman("", "diff", s.container); diff != s.untouched {
		s.t.Errorf("the container changed files of the image:\n%s", diff)
	}
	s.podman("", "rm", s.container)
	s.container = ""
}

// checkReadOnly checks that the container refuses a write outside the mounts.
func (s *imageSite) checkReadOnly() {
	s.t.Helper()
	for _, dir := range []string{"/", "/etc", "/run", "/tmp", "/var/tmp", "/var/spool"} {
		output, err := exec.Command("podman", "exec", "--user", "0", s.container, "touch", filepath.Join(dir, "probe")).CombinedOutput()
		if err == nil || !strings.Contains(string(output), "Read-only file system") {
			s.t.Errorf("a write to %s was not refused as read-only: %v %s", dir, err, output)
		}
	}
}

// checkOwners checks that every file on the host belongs to the user who runs
// Podman. The files in a volume must belong to the user of the image.
func (s *imageSite) checkOwners() {
	s.t.Helper()
	if runtime.GOOS == "darwin" {
		if others := s.shell(`find /etc/gonn /var/spool/news ! -user gonn -o ! -group gonn`); others != "" {
			s.t.Errorf("files that do not belong to gonn:\n%s", others)
		}
		return
	}
	files := 0
	for _, dir := range []string{s.etc, s.spool} {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			files++
			owner := info.Sys().(*syscall.Stat_t)
			if int(owner.Uid) != os.Getuid() || int(owner.Gid) != os.Getgid() {
				s.t.Errorf("%s belongs to %d:%d; want %d:%d", path, owner.Uid, owner.Gid, os.Getuid(), os.Getgid())
			}
			return nil
		})
		if err != nil {
			s.t.Error(err)
		}
	}
	s.t.Logf("all %d files and directories belong to the user who runs Podman", files)
}
