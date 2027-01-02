package site

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/moderators"
)

func TestInitCreatesSiteThatReads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if err := Init(dir, "", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{File, "tls/cert.pem", "tls/key.pem", "storage/default.cycbuff", "storage/junk.cycbuff", "storage/spam.cycbuff", storageFile, "peers"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("Init did not create %s: %v", name, err)
		}
	}
	if info, err := os.Stat(filepath.Join(dir, "nnrp")); err != nil || info.Mode() != os.ModeDir|0700 {
		t.Errorf("nnrp after Init: %v, %v; want a directory of mode 0700", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "nnrp", moderators.File)); err != nil || string(data) != moderators.Default {
		t.Errorf("moderators list after Init = %q, %v; want INN's sample", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".init.lock")); !os.IsNotExist(err) {
		t.Errorf("Init left its lock behind: %v", err)
	}
	cfg, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := defaultConfig(); !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Read after Init = %+v; want %+v", cfg, want)
	}
	if _, err := cfg.LoadCertificate(dir); err != nil {
		t.Fatalf("LoadCertificate of the generated certificate: %v", err)
	}
	if err := Init(dir, "", "", ""); err == nil || !strings.Contains(err.Error(), "already initialized") {
		t.Fatalf("second Init = %v; want already initialized", err)
	}
	if err := Init(dir, filepath.Join(dir, "storage"), "", ""); err == nil || !strings.Contains(err.Error(), "already initialized") {
		t.Fatalf("second Init with its storage directory = %v; want already initialized", err)
	}
}

func TestInitUsesGivenCertificate(t *testing.T) {
	files := TLSSettings{Certificate: "cert.pem", Key: "key.pem"}
	certs := t.TempDir()
	if err := GenerateCertificate(certs, files); err != nil {
		t.Fatal(err)
	}
	cert, key := filepath.Join(certs, files.Certificate), filepath.Join(certs, files.Key)

	dir := filepath.Join(t.TempDir(), "site")
	if err := Init(dir, "", cert, ""); err == nil {
		t.Fatal("Init accepted a certificate without a key")
	}
	if err := Init(dir, "", cert, key); err != nil {
		t.Fatal(err)
	}
	cfg, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLS.Certificate != cert || cfg.TLS.Key != key {
		t.Fatalf("TLS = %+v; want the given files", cfg.TLS)
	}
	if _, err := os.Stat(filepath.Join(dir, "tls")); !os.IsNotExist(err) {
		t.Errorf("Init created a tls directory for a given certificate: %v", err)
	}
}

func TestLoadCertificateRefusesMissingFiles(t *testing.T) {
	cfg := defaultConfig()
	if _, err := cfg.LoadCertificate(t.TempDir()); err == nil {
		t.Fatal("LoadCertificate accepted missing files")
	}
}

// minimalSite holds the settings that have no default when site.yaml omits
// them.
const minimalSite = `tls: {certificate: c.pem, key: k.pem}
paths: {storage: s, peers: p, nnrp: n, control-socket: run/c.sock}
`

func writeSite(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, File), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadKeepsDefaultsAndRefusesUnknownKeys(t *testing.T) {
	cfg, err := Read(writeSite(t, minimalSite))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PathIdentity != "gonn" || cfg.Articles != DefaultArticleSettings() {
		t.Fatalf("omitted settings = %q, %+v; want the defaults", cfg.PathIdentity, cfg.Articles)
	}
	if cfg.Reader.PostsPerHour != 60 || cfg.Reader.ModeratedPostsPerHour != 10 {
		t.Fatalf("omitted post limits = %+v; want 60 and 10", cfg.Reader)
	}
	// 0 is a value of its own, no limit, and survives a save.
	cfg, err = Read(writeSite(t, minimalSite+"reader: {posts-per-hour: 0}\n"))
	if err != nil || cfg.Reader.PostsPerHour != 0 || cfg.Reader.ModeratedPostsPerHour != 10 {
		t.Fatalf("posts-per-hour 0 read as %+v, %v; want 0 and 10", cfg.Reader, err)
	}
	if shown := shownValue(t, cfg, "reader.posts-per-hour"); shown != "0" {
		t.Fatalf("posts-per-hour 0 is saved as %s", shown)
	}
	// A site that only switches the listener on offers the peers' app.
	cfg, err = Read(writeSite(t, minimalSite+"web: {enabled: true, address: \"127.0.0.1:8443\"}\n"))
	if err != nil || !cfg.Web.Peers || cfg.Web.Readers || cfg.Web.Admin {
		t.Fatalf("omitted web apps read as %+v, %v; want the peers' app alone", cfg.Web, err)
	}
	if _, err := Read(writeSite(t, minimalSite+"withdrawal: {window: 1h}\n")); err != nil {
		t.Fatalf("Read refused the retired withdrawal section: %v", err)
	}
	for name, content := range map[string]string{
		"unknown key":     minimalSite + "colour: blue\n",
		"second document": minimalSite + "---\npath-identity: other\n",
		"invalid value":   minimalSite + "articles: {max-bytes: 0}\n",
		"wrong type":      minimalSite + "articles: {history-window: soon}\n",
	} {
		if _, err := Read(writeSite(t, content)); err == nil || !strings.Contains(err.Error(), File) {
			t.Errorf("%s: Read = %v; want an error naming %s", name, err, File)
		}
	}
	if _, err := Read(t.TempDir()); !os.IsNotExist(err) {
		t.Errorf("Read of a missing site = %v; want not exist", err)
	}
}

func TestValidateRefusesInvalidSettings(t *testing.T) {
	if err := defaultConfig().Validate(); err != nil {
		t.Fatalf("the default configuration is invalid: %v", err)
	}
	for _, tc := range []struct {
		change func(*Config)
		want   string
	}{
		{func(c *Config) { c.PathIdentity = "" }, "path-identity"},
		{func(c *Config) { c.MailComplaintsTo = "not a mailbox" }, "mail-complaints-to"},
		{func(c *Config) { c.MailComplaintsTo = "Ünïcode <news@example.org>" }, "mail-complaints-to"},
		{func(c *Config) { c.Articles.MaxBytes = 0 }, "articles.max-bytes"},
		{func(c *Config) { c.Articles.HistoryWindow = -time.Hour }, "articles.history-window"},
		{func(c *Config) { c.Articles.OwnerWithdrawalWindow = 0 }, "articles.owner-withdrawal-window"},
		{func(c *Config) { c.Articles.CrosspostLimit = 0 }, "articles.crosspost-limit"},
		{func(c *Config) { c.Spam.Binary = "on" }, "spam.binary"},
		{func(c *Config) { c.Articles.ExpireAt = "3pm" }, "articles.expire-at"},
		{func(c *Config) { c.Reader.PostsPerHour = -1 }, "reader.posts-per-hour"},
		{func(c *Config) { c.Reader.ModeratedPostsPerHour = -1 }, "reader.moderated-posts-per-hour"},
		{func(c *Config) { c.TLS.Key = "" }, "tls.key"},
		{func(c *Config) { c.Paths.NNRP = "" }, "paths.nnrp"},
		{func(c *Config) { c.Paths.Control = "" }, "paths.control-socket"},
		{func(c *Config) { c.NNTP = NNTPSettings{Enabled: true} }, "nntp needs"},
		{func(c *Config) { c.Web = WebSettings{Enabled: true} }, "web.address"},
		{func(c *Config) { c.Reader.MaxSessionsPerAccount = -1 }, "reader.max-sessions-per-account"},
		{func(c *Config) { c.Web.MaxConnectionsPerAddress = -1 }, "web.max-connections-per-address"},
		{func(c *Config) { c.Metrics = MetricsSettings{Enabled: true} }, "metrics.address"},
		{func(c *Config) { c.NNTP.StartTLS = "localhost" }, "nntp.starttls"},
		{func(c *Config) { c.NNTP.Implicit = "127.0.0.1:nntps" }, "nntp.implicit-tls must use a numeric TCP port"},
	} {
		cfg := defaultConfig()
		tc.change(&cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Validate = %v; want an error about %s", err, tc.want)
		}
	}
}

func TestSetChangesOneSetting(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		check       func(Config) bool
	}{
		{"path-identity", "news.example.org", func(c Config) bool { return c.PathIdentity == "news.example.org" }},
		{"mail-complaints-to", "abuse@example.org", func(c Config) bool { return c.MailComplaintsTo == "abuse@example.org" }},
		{"nntp.enabled", "false", func(c Config) bool { return !c.NNTP.Enabled }},
		{"nntp.implicit-tls", "127.0.0.1:2563", func(c Config) bool { return c.NNTP.Implicit == "127.0.0.1:2563" }},
		{"nntp.starttls", "", func(c Config) bool { return c.NNTP.StartTLS == "" }},
		{"reader.enabled", "true", func(c Config) bool { return c.Reader.Enabled }},
		{"reader.posts-per-hour", "0", func(c Config) bool { return c.Reader.PostsPerHour == 0 }},
		{"reader.moderated-posts-per-hour", "3", func(c Config) bool { return c.Reader.ModeratedPostsPerHour == 3 }},
		{"web.enabled", "true", func(c Config) bool { return c.Web.Enabled }},
		{"web.address", "127.0.0.1:9443", func(c Config) bool { return c.Web.Address == "127.0.0.1:9443" }},
		{"web.peers", "false", func(c Config) bool { return !c.Web.Peers }},
		{"web.show-version", "false", func(c Config) bool { return !c.Web.ShowVersion }},
		{"web.readers", "true", func(c Config) bool { return c.Web.Readers }},
		{"web.admin", "true", func(c Config) bool { return c.Web.Admin }},
		{"metrics.token-file", "metrics.token", func(c Config) bool { return c.Metrics.TokenFile == "metrics.token" }},
		{"tls.key", "other.pem", func(c Config) bool { return c.TLS.Key == "other.pem" }},
		{"articles.max-bytes", "1024", func(c Config) bool { return c.Articles.MaxBytes == 1024 }},
		{"articles.crosspost-limit", "3", func(c Config) bool { return c.Articles.CrosspostLimit == 3 }},
		{"articles.history-window", "48h", func(c Config) bool { return c.Articles.HistoryWindow == 48*time.Hour }},
		{"articles.owner-withdrawal-window", "1h", func(c Config) bool { return c.Articles.OwnerWithdrawalWindow == time.Hour }},
		{"articles.expire-at", "04:00", func(c Config) bool { return c.Articles.ExpireAt == "04:00" }},
	} {
		cfg := defaultConfig()
		if err := cfg.Set(tc.name, tc.value); err != nil || !tc.check(cfg) {
			t.Errorf("Set(%q, %q) = %v, giving %+v", tc.name, tc.value, err, cfg)
		}
	}
	for _, bad := range [][2]string{
		{"nntp.enabled", "maybe"},
		{"articles.max-bytes", "1KiB"},
		{"spam.binary", "on"},
		{"spam.crosspost-limit", "0"},
		{"web.max-connections-per-address", "0"},
		{"reader.max-sessions-per-account", "0"},
		{"spam.binary-groups", "a..b"},
		{"reader.posts-per-hour", "-1"},
		{"articles.history-window", "90"},
		{"paths.storage", "elsewhere"},
		{"articles.unknown", "1"},
		{"nntp", "on"},
		{"transit.starttls", "127.0.0.1:1119"},
	} {
		cfg := defaultConfig()
		if err := cfg.Set(bad[0], bad[1]); err == nil {
			t.Errorf("Set(%q, %q) accepted", bad[0], bad[1])
		} else if !reflect.DeepEqual(cfg, defaultConfig()) {
			t.Errorf("refused Set(%q, %q) changed the configuration", bad[0], bad[1])
		}
	}
}
