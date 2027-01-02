package site

import (
	"fmt"
	"maps"
	"net"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamfilter"

	"go.yaml.in/yaml/v3"
)

// Kind is the syntax of a setting's value. Every source, site.yaml, a
// variable or a flag, takes the same syntax.
type Kind int

const (
	// Count is a positive integer.
	Count Kind = iota
	// CountOrZero is a positive integer, or 0 to turn the feature off.
	CountOrZero
	// Duration is a positive Go duration such as 500ms or 10m.
	Duration
	// Size is a positive byte count with a unit: KiB, MiB or GiB (K, KB,
	// M, MB, G and GB mean the same binary units).
	Size
	// SizeOrZero is a size, or 0 to turn the feature off.
	SizeOrZero
	// Bool is true or false.
	Bool
	// String is any text, which the setting may check further.
	String
	// Address is a listening address, host:port with a numeric port, or
	// empty for none.
	Address
)

// String names the kind as the reference docs do.
func (k Kind) String() string {
	switch k {
	case Count:
		return "integer"
	case CountOrZero:
		return "integer or 0"
	case Duration:
		return "duration"
	case Size:
		return "size"
	case SizeOrZero:
		return "size or 0"
	case Bool:
		return "boolean"
	case String:
		return "string"
	case Address:
		return "address"
	}
	return "unknown"
}

// Setting is one entry of the settings table: a setting with its site.yaml
// key, variable and serve flag. Two sorts share the table: the runtime
// settings, which RuntimeFrom resolves into Runtime, and the settings of the
// site configuration, which Effective resolves into a Config.
type Setting struct {
	// Key is the dotted site.yaml key, such as sync.interval. The serve
	// flag has the same name.
	Key string
	// Env is the environment variable, such as GONN_SYNC_INTERVAL.
	Env  string
	Kind Kind
	// Default is the built-in value in the key's syntax: for a runtime
	// setting the value without any source, for a setting of the site
	// configuration the value gonn init writes. It is empty when the
	// default follows from other values (Description says how) or when
	// there is none.
	Default string
	// Description is one line for the docs and the flag's help.
	Description string
	// Reload reports whether gonn reload applies a change. When false, the
	// setting takes effect at the next start.
	Reload bool
	// InPair is set for a setting that has to change together with another one, so
	// that it is edited in site.yaml and reloaded, although config set takes it.
	InPair bool
	// Web says whether the web admin interface may change the setting, and if not,
	// why. Each setting has to say it.
	Web WebRule
	// Secret is set for a setting that names the file of a secret. Somebody may put
	// the secret itself there by mistake, so the web only shows whether it is set.
	Secret bool

	// place is the setting's field in Config: a *Text for a runtime
	// setting, else a typed field, an *int for a count, a *time.Duration
	// for a duration, a *bool for a boolean and a *string for a string or
	// an address.
	place func(*Config) any
	// check, when set, checks a string further. name is how errors refer
	// to the setting.
	check func(name, text string) error
	// field is the Runtime field a runtime setting's value goes to: an
	// *int for a count, a *time.Duration for a duration, an *int64 for a
	// size and a *bool for a boolean. It is nil for the settings of the site configuration.
	field func(*Runtime) any
	// effective, when set, is the value in use when the field is zero.
	effective func(Runtime) any
}

// Flag is the setting's serve flag, such as --sync.interval.
func (s Setting) Flag() string {
	return "--" + s.Key
}

// settingsTable lists every setting: those of the site configuration in
// the order of site.yaml, then the runtime settings.
var settingsTable = slices.Concat(siteTable, runtimeTable)

// siteTable lists the settings of the site configuration, the site.yaml
// keys that came before the settings table, except the paths, which only
// site.yaml sets. Reload applies each.
var siteTable = []Setting{
	{Key: "path-identity", Env: "GONN_PATH_IDENTITY", Kind: String, Default: "gonn", Reload: true, Web: WebMay,
		Description: "This site's name in Path, and the domain of generated Message-IDs.",
		place:       func(c *Config) any { return &c.PathIdentity }, check: checkPathIdentity},
	{Key: "mail-complaints-to", Env: "GONN_MAIL_COMPLAINTS_TO", Kind: String, Reload: true, Web: WebMay,
		Description: "Abuse address added to Injection-Info on local posts; empty for none.",
		place:       func(c *Config) any { return &c.MailComplaintsTo }, check: checkMailbox},
	{Key: "nntp.enabled", Env: "GONN_NNTP_ENABLED", Kind: Bool, Default: "true", Reload: true, Web: WebMay,
		Description: "Accept NNTP connections from peers and readers.",
		place:       func(c *Config) any { return &c.NNTP.Enabled }},
	{Key: "nntp.implicit-tls", Env: "GONN_NNTP_IMPLICIT_TLS", Kind: Address, Default: "127.0.0.1:1563", Reload: true, Web: WebMay,
		Description: "NNTP listener with implicit TLS, for peers and readers; empty for none.",
		place:       func(c *Config) any { return &c.NNTP.Implicit }},
	{Key: "nntp.starttls", Env: "GONN_NNTP_STARTTLS", Kind: Address, Default: "127.0.0.1:1119", Reload: true, Web: WebMay,
		Description: "NNTP listener with mandatory STARTTLS, for peers and readers; empty for none.",
		place:       func(c *Config) any { return &c.NNTP.StartTLS }},
	{Key: "reader.enabled", Env: "GONN_READER_ENABLED", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Let MODE READER switch an NNTP session to reader mode, for newsreaders.",
		place:       func(c *Config) any { return &c.Reader.Enabled }},
	{Key: "reader.posts-per-hour", Env: "GONN_READER_POSTS_PER_HOUR", Kind: CountOrZero, Default: "60", Reload: true, Web: WebMay,
		Description: "Most posts of one reader account in an hour; 0 for no limit.",
		place:       func(c *Config) any { return &c.Reader.PostsPerHour }},
	{Key: "reader.moderated-posts-per-hour", Env: "GONN_READER_MODERATED_POSTS_PER_HOUR", Kind: CountOrZero, Default: "10", Reload: true, Web: WebMay,
		Description: "Most posts of one reader account forwarded to moderators in an hour; 0 for no limit.",
		place:       func(c *Config) any { return &c.Reader.ModeratedPostsPerHour }},
	{Key: "reader.max-sessions-per-account", Env: "GONN_READER_MAX_SESSIONS_PER_ACCOUNT", Kind: Count, Default: "16", Reload: true, Web: WebMay,
		Description: "NNTP sessions of one reader account at once.",
		place:       func(c *Config) any { return &c.Reader.MaxSessionsPerAccount }},
	{Key: "web.enabled", Env: "GONN_WEB_ENABLED", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Serve the web apps and authenticated /metrics over HTTPS.",
		place:       func(c *Config) any { return &c.Web.Enabled }},
	{Key: "web.address", Env: "GONN_WEB_ADDRESS", Kind: Address, Default: "127.0.0.1:8443", Reload: true, Web: WebMay,
		Description: "Management HTTPS listener; required when web is enabled.",
		place:       func(c *Config) any { return &c.Web.Address }},
	{Key: "web.peers", Env: "GONN_WEB_PEERS", Kind: Bool, Default: "true", Reload: true, Web: WebMay,
		Description: "Offer the peers' subscription app and API at /peers/.",
		place:       func(c *Config) any { return &c.Web.Peers }},
	{Key: "web.readers", Env: "GONN_WEB_READERS", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Offer the newsreader and its API at /readers/.",
		place:       func(c *Config) any { return &c.Web.Readers }},
	{Key: "web.admin", Env: "GONN_WEB_ADMIN", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Offer the admin interface and its API at /admin/.",
		place:       func(c *Config) any { return &c.Web.Admin }},
	{Key: "web.show-version", Env: "GONN_WEB_SHOW_VERSION", Kind: Bool, Default: "true", Reload: true, Web: WebMay,
		Description: "Show the version of gonn on the welcome page at /, which needs no login.",
		place:       func(c *Config) any { return &c.Web.ShowVersion }},
	{Key: "web.login-wait", Env: "GONN_WEB_LOGIN_WAIT", Kind: Duration, Default: "20s", Reload: true, Web: WebMay,
		Description: "How long a web login waits for a password check slot before it gets 503.",
		place:       func(c *Config) any { return &c.Web.LoginWait }},
	{Key: "web.max-connections-per-address", Env: "GONN_WEB_MAX_CONNECTIONS_PER_ADDRESS", Kind: Count, Default: "100", Reload: true, Web: WebMay,
		Description: "Web connections from one address (IPv6 by /64) at once; loopback and trusted proxies have no such limit.",
		place:       func(c *Config) any { return &c.Web.MaxConnectionsPerAddress }},
	{Key: "web.trusted-proxies", Env: "GONN_WEB_TRUSTED_PROXIES", Kind: String, Reload: true, Web: WebTrustsAddresses,
		Description: "Reverse proxies whose X-Forwarded-For gives the client's address, as addresses and networks separated by commas; empty for none.",
		place:       func(c *Config) any { return &c.Web.TrustedProxies }, check: checkProxies},
	{Key: "search.enabled", Env: "GONN_SEARCH_ENABLED", Kind: Bool, Default: "true", Reload: true, Web: WebMay,
		Description: "Keep a file of all subjects and authors, for searches; false deletes it.",
		place:       func(c *Config) any { return &c.Search.Enabled }},
	{Key: "metrics.token-file", Env: "GONN_METRICS_TOKEN_FILE", Kind: String, Reload: true, Web: WebNamesFile, Secret: true,
		Description: "File holding the bearer token for /metrics on the management listener; empty for none.",
		place:       func(c *Config) any { return &c.Metrics.TokenFile }},
	{Key: "metrics.enabled", Env: "GONN_METRICS_ENABLED", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Serve metrics over plain HTTP, without authentication.",
		place:       func(c *Config) any { return &c.Metrics.Enabled }},
	{Key: "metrics.address", Env: "GONN_METRICS_ADDRESS", Kind: Address, Default: "127.0.0.1:9564", Reload: true, Web: WebMay,
		Description: "Plain HTTP metrics listener; required when metrics is enabled.",
		place:       func(c *Config) any { return &c.Metrics.Address }},
	{Key: "articles.max-bytes", Env: "GONN_ARTICLES_MAX_BYTES", Kind: Count, Default: "131072", Reload: true, Web: WebMay,
		Description: "Largest article accepted from peers or readers, in bytes.",
		place:       func(c *Config) any { return &c.Articles.MaxBytes }},
	{Key: "articles.history-window", Env: "GONN_ARTICLES_HISTORY_WINDOW", Kind: Duration, Default: "2160h", Reload: true, Web: WebMay,
		Description: "How long history remembers a Message-ID, and the oldest Date accepted.",
		place:       func(c *Config) any { return &c.Articles.HistoryWindow }},
	{Key: "articles.expire-at", Env: "GONN_ARTICLES_EXPIRE_AT", Kind: String, Default: DefaultExpiryTime, Reload: true, Web: WebMay,
		Description: "Daily expiry time, server-local, as HH:MM.",
		place:       func(c *Config) any { return &c.Articles.ExpireAt }, check: checkExpiryTime},
	{Key: "articles.crosspost-limit", Env: "GONN_ARTICLES_CROSSPOST_LIMIT", Kind: Count, Default: "5", Reload: true, Web: WebMay,
		Description: "Most distinct groups in a reader post.",
		place:       func(c *Config) any { return &c.Articles.CrosspostLimit }},
	{Key: "articles.owner-withdrawal-window", Env: "GONN_ARTICLES_OWNER_WITHDRAWAL_WINDOW", Kind: Duration, Default: "720h", Reload: true, Web: WebMay,
		Description: "How long a reader can cancel or supersede their own post.",
		place:       func(c *Config) any { return &c.Articles.OwnerWithdrawalWindow }},
	{Key: "articles.junk", Env: "GONN_ARTICLES_JUNK", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Keep articles that name no carried group in the group junk; needs a metabuf junk.",
		place:       func(c *Config) any { return &c.Articles.Junk }},
	{Key: "articles.strict-cancels", Env: "GONN_ARTICLES_STRICT_CANCELS", Kind: Bool, Default: "false", Reload: true, Web: WebMay,
		Description: "Cancel and supersede only articles with a Cancel-Lock.",
		place:       func(c *Config) any { return &c.Articles.StrictCancels }},
	{Key: "spam.exempt-moderated", Env: "GONN_SPAM_EXEMPT_MODERATED", Kind: Bool, Default: "true", Reload: true, Web: WebMay,
		Description: "Leave articles out of the spam filter if all carried groups that they name are moderated.",
		place:       func(c *Config) any { return &c.Spam.ExemptModerated }},
	{Key: "spam.crosspost", Env: "GONN_SPAM_CROSSPOST", Kind: String, Default: "report", Reload: true, Web: WebMay,
		Description: "Check of articles of peers in too many groups: off, report or drop.",
		place:       func(c *Config) any { return (*string)(&c.Spam.Crosspost) }, check: spamfilter.CheckMode},
	{Key: "spam.crosspost-limit", Env: "GONN_SPAM_CROSSPOST_LIMIT", Kind: Count, Default: "14", Reload: true, Web: WebMay,
		Description: "Most groups that an article of a peer may name without a hit.",
		place:       func(c *Config) any { return &c.Spam.CrosspostLimit }},
	{Key: "spam.binary", Env: "GONN_SPAM_BINARY", Kind: String, Default: "report", Reload: true, Web: WebMay,
		Description: "Check of binaries in groups that do not take them: off, report or drop.",
		place:       func(c *Config) any { return (*string)(&c.Spam.Binary) }, check: spamfilter.CheckMode},
	{Key: "spam.binary-groups", Env: "GONN_SPAM_BINARY_GROUPS", Kind: String, Reload: true, Web: WebMay,
		Description: "Group pattern of the groups that take binaries, besides those with binaries as a part of their name; empty for no others.",
		place:       func(c *Config) any { return &c.Spam.BinaryGroups }, check: spamfilter.CheckGroups},
	{Key: "spam.body", Env: "GONN_SPAM_BODY", Kind: String, Default: "report", Reload: true, Web: WebMay,
		Description: "Check for the same text again and again: off, report or drop.",
		place:       func(c *Config) any { return (*string)(&c.Spam.Body) }, check: spamfilter.CheckMode},
	{Key: "spam.body-limit", Env: "GONN_SPAM_BODY_LIMIT", Kind: Count, Default: "5", Reload: true, Web: WebMay,
		Description: "Most articles with the same text without a hit.",
		place:       func(c *Config) any { return &c.Spam.BodyLimit }},
	{Key: "spam.body-followup-limit", Env: "GONN_SPAM_BODY_FOLLOWUP_LIMIT", Kind: Count, Default: "10", Reload: true, Web: WebMay,
		Description: "Most articles with the same text without a hit, if they are follow-ups.",
		place:       func(c *Config) any { return &c.Spam.BodyFollowupLimit }},
	{Key: "spam.sender", Env: "GONN_SPAM_SENDER", Kind: String, Default: "report", Reload: true, Web: WebMay,
		Description: "Check for many articles with the same sender, subject and number of lines: off, report or drop.",
		place:       func(c *Config) any { return (*string)(&c.Spam.Sender) }, check: spamfilter.CheckMode},
	{Key: "spam.sender-limit", Env: "GONN_SPAM_SENDER_LIMIT", Kind: Count, Default: "20", Reload: true, Web: WebMay,
		Description: "Most articles with the same sender, subject and number of lines without a hit.",
		place:       func(c *Config) any { return &c.Spam.SenderLimit }},
	{Key: "spam.host", Env: "GONN_SPAM_HOST", Kind: String, Default: "report", Reload: true, Web: WebMay,
		Description: "Check for many articles with the same posting host and number of lines: off, report or drop.",
		place:       func(c *Config) any { return (*string)(&c.Spam.Host) }, check: spamfilter.CheckMode},
	{Key: "spam.host-limit", Env: "GONN_SPAM_HOST_LIMIT", Kind: Count, Default: "20", Reload: true, Web: WebMay,
		Description: "Most articles with the same posting host and number of lines without a hit.",
		place:       func(c *Config) any { return &c.Spam.HostLimit }},
	{Key: "tls.certificate", Env: "GONN_TLS_CERTIFICATE", Kind: String, Default: "tls/cert.pem", Reload: true, Web: WebNamesFile, InPair: true,
		Description: "PEM certificate chain, leaf first.",
		place:       func(c *Config) any { return &c.TLS.Certificate }},
	{Key: "tls.key", Env: "GONN_TLS_KEY", Kind: String, Default: "tls/key.pem", Reload: true, Web: WebNamesFile, InPair: true,
		Description: "PEM private key matching the certificate; private to the daemon user.",
		place:       func(c *Config) any { return &c.TLS.Key }},
	{Key: "login.deadline", Env: "GONN_LOGIN_DEADLINE", Kind: Duration, Default: "20s", Reload: true, Web: WebMay,
		Description: "How long an NNTP session may take from connecting to logging in; a reload applies to sessions accepted after it.",
		place:       func(c *Config) any { return &c.Login.Deadline }},
	{Key: "mail.server", Env: "GONN_MAIL_SERVER", Kind: String, Reload: true, Web: WebGetsMailPassword,
		Description: "Mail server to submit to, as host or host:port, port 587 by default; empty turns mail off.",
		place:       func(c *Config) any { return &c.Mail.Server }, check: checkMailServer},
	{Key: "mail.username", Env: "GONN_MAIL_USERNAME", Kind: String, Reload: true, Web: WebGetsMailPassword,
		Description: "Login name at the mail server.",
		place:       func(c *Config) any { return &c.Mail.Username }, check: checkMailUsername},
	{Key: "mail.password-file", Env: "GONN_MAIL_PASSWORD_FILE", Kind: String, Reload: true, Web: WebNamesFile, Secret: true,
		Description: "File holding the password for the mail server; private to the daemon user.",
		place:       func(c *Config) any { return &c.Mail.PasswordFile }},
	{Key: "mail.from", Env: "GONN_MAIL_FROM", Kind: String, Reload: true, Web: WebSendsMail,
		Description: "This site's own mail address, also the envelope sender of every mail.",
		place:       func(c *Config) any { return &c.Mail.From }, check: checkMailFrom},
	{Key: "mail.timeout", Env: "GONN_MAIL_TIMEOUT", Kind: Duration, Default: "30s", Reload: true, Web: WebMay,
		Description: "Time limit for submitting one mail, from the wait for a free place to the server's answer.",
		place:       func(c *Config) any { return &c.Mail.Timeout }},
	{Key: "mail.ca-file", Env: "GONN_MAIL_CA_FILE", Kind: String, Reload: true, Web: WebNamesFile,
		Description: "PEM certificates to trust for the mail server in place of the system's; empty for the system's.",
		place:       func(c *Config) any { return &c.Mail.CAFile }},
	{Key: "controls.check-signatures", Env: "GONN_CONTROLS_CHECK_SIGNATURES", Kind: Bool, Default: "true", Reload: true, Web: WebMay,
		Description: "Check the signatures of control messages, so that genuine ones take effect at once; false to check none.",
		place:       func(c *Config) any { return &c.Controls.CheckSignatures }},
}

// runtimeTable lists the runtime settings, in the order of the
// runtime-settings log line.
var runtimeTable = []Setting{
	{Key: "concurrency.threads", Env: "GONN_THREADS", Kind: Count, Web: WebAtRestart,
		Description: "OS threads running Go code (GOMAXPROCS); defaults to the CPU count or the container's CPU limit.",
		place:       func(c *Config) any { return &c.Concurrency.Threads },
		field:       func(r *Runtime) any { return &r.Threads }},
	{Key: "concurrency.ingest-workers", Env: "GONN_INGEST_WORKERS", Kind: Count, Web: WebAtRestart,
		Description: "Articles being filed at once across all transit sessions; defaults to 8 per thread.",
		place:       func(c *Config) any { return &c.Concurrency.IngestWorkers },
		field:       func(r *Runtime) any { return &r.IngestWorkers }},
	{Key: "concurrency.max-sessions", Env: "GONN_MAX_SESSIONS", Kind: Count, Default: "256", Web: WebAtRestart,
		Description: "Concurrent NNTP sessions, of peers and readers together.",
		place:       func(c *Config) any { return &c.Concurrency.MaxSessions },
		field:       func(r *Runtime) any { return &r.MaxSessions }},
	{Key: "login.max-sessions-per-address", Env: "GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS", Kind: Count, Default: "8", Web: WebAtRestart,
		Description: "Concurrent NNTP sessions from one address (IPv6 by /64) that have not logged in.",
		place:       func(c *Config) any { return &c.Login.MaxSessionsPerAddress },
		field:       func(r *Runtime) any { return &r.MaxLoginSessionsPerAddress },
		effective:   func(r Runtime) any { return r.LoginSessionsPerAddress() }},
	{Key: "concurrency.write-batch", Env: "GONN_WRITE_BATCH", Kind: Count, Default: "256", Web: WebAtRestart,
		Description: "Most article filings that share one commit.",
		place:       func(c *Config) any { return &c.Concurrency.WriteBatch },
		field:       func(r *Runtime) any { return &r.WriteBatch }},
	{Key: "transit.outbound-window", Env: "GONN_OUTBOUND_WINDOW", Kind: Count, Default: "256", Web: WebAtRestart,
		Description: "Most CHECK commands awaiting a reply on each streaming connection to a downstream.",
		place:       func(c *Config) any { return &c.Transit.OutboundWindow },
		field:       func(r *Runtime) any { return &r.OutboundWindow }},
	{Key: "sync.interval", Env: "GONN_SYNC_INTERVAL", Kind: Duration, Default: "1s", Web: WebAtRestart,
		Description: "Time between sync rounds.",
		place:       func(c *Config) any { return &c.Sync.Interval },
		field:       func(r *Runtime) any { return &r.Spool.SyncInterval }},
	{Key: "sync.bytes", Env: "GONN_SYNC_BYTES", Kind: Size, Default: "64MiB", Web: WebAtRestart,
		Description: "Bytes written to one buffer since its last sync that start a round early.",
		place:       func(c *Config) any { return &c.Sync.Bytes },
		field:       func(r *Runtime) any { return &r.Spool.SyncBytes }},
	{Key: "sync.spool-reserve", Env: "GONN_SPOOL_RESERVE", Kind: Size, Default: "64MiB", Web: WebAtRestart,
		Description: "Positions reserved ahead of the write position by each cursor update, at most a sixteenth of each buffer.",
		place:       func(c *Config) any { return &c.Sync.SpoolReserve },
		field:       func(r *Runtime) any { return &r.Spool.Reserve }},
	{Key: "metrics.storage-interval", Env: "GONN_STORAGE_METRICS_INTERVAL", Kind: Duration, Default: "1m", Web: WebAtRestart,
		Description: "How often the article count of each buffer in gonn stats is refreshed.",
		place:       func(c *Config) any { return &c.Metrics.StorageInterval },
		field:       func(r *Runtime) any { return &r.StorageMetricsInterval },
		effective:   func(r Runtime) any { return r.StorageMetricsPeriod() }},
	{Key: "disk.min-free", Env: "GONN_MIN_FREE", Kind: SizeOrZero, Default: "1GiB", Web: WebAtRestart,
		Description: "Free space below which admission pauses; 0 turns the check off.",
		place:       func(c *Config) any { return &c.Disk.MinFree },
		field:       func(r *Runtime) any { return &r.MinFree }},
	{Key: "metadata.check-at-start", Env: "GONN_METADATA_CHECK_AT_START", Kind: Bool, Default: "true", Web: WebAtRestart,
		Description: "Check both stores for damage at start, every page of metadata.sqlite and every block of articles.pebble. It takes longer as they grow.",
		place:       func(c *Config) any { return &c.Metadata.CheckAtStart },
		field:       func(r *Runtime) any { return &r.CheckMetadataAtStart }},
	{Key: "metadata.article-cache", Env: "GONN_ARTICLE_CACHE", Kind: Size, Web: WebAtRestart,
		Description: "Memory for the tables of the article store; defaults to 16 MiB per thread, at least 256 MiB and at most 1 GiB.",
		place:       func(c *Config) any { return &c.Metadata.ArticleCache },
		field:       func(r *Runtime) any { return &r.ArticleCache }},
	{Key: "login.window", Env: "GONN_LOGIN_WINDOW", Kind: Duration, Default: "10m", Web: WebAtRestart,
		Description: "How long a login failure count lasts after its latest failure.",
		place:       func(c *Config) any { return &c.Login.Window },
		field:       func(r *Runtime) any { return &r.Login.Window }},
	{Key: "login.delay-after", Env: "GONN_LOGIN_DELAY_AFTER", Kind: Count, Default: "5", Web: WebAtRestart,
		Description: "Failures of an address or a name after which each further login attempt waits.",
		place:       func(c *Config) any { return &c.Login.DelayAfter },
		field:       func(r *Runtime) any { return &r.Login.DelayAfter }},
	{Key: "login.max-delay", Env: "GONN_LOGIN_MAX_DELAY", Kind: Duration, Default: "30s", Web: WebAtRestart,
		Description: "Longest wait before a login attempt.",
		place:       func(c *Config) any { return &c.Login.MaxDelay },
		field:       func(r *Runtime) any { return &r.Login.MaxDelay }},
	{Key: "login.lockout-after", Env: "GONN_LOGIN_LOCKOUT_AFTER", Kind: CountOrZero, Default: "20", Web: WebAtRestart,
		Description: "Failures of an address that lock it out; 0 turns the lockout off.",
		place:       func(c *Config) any { return &c.Login.LockoutAfter },
		field:       func(r *Runtime) any { return &r.Login.LockoutAfter }},
	{Key: "login.lockout", Env: "GONN_LOGIN_LOCKOUT", Kind: Duration, Default: "15m", Web: WebAtRestart,
		Description: "How long an address stays locked out.",
		place:       func(c *Config) any { return &c.Login.Lockout },
		field:       func(r *Runtime) any { return &r.Login.Lockout }},
	{Key: "controls.max-pending", Env: "GONN_MAX_PENDING_CONTROLS", Kind: Count, Default: "10000", Web: WebAtRestart,
		Description: "Most newgroup, rmgroup and checkgroups control messages pending review.",
		place:       func(c *Config) any { return &c.Controls.MaxPending },
		field:       func(r *Runtime) any { return &r.MaxPendingControls },
		effective:   func(r Runtime) any { return r.PendingControlLimit() }},
	{Key: "controls.checkgroups-max-bytes", Env: "GONN_CHECKGROUPS_MAX_BYTES", Kind: Size, Default: "1MiB", Web: WebAtRestart,
		Description: "Largest checkgroups body that is listed.",
		place:       func(c *Config) any { return &c.Controls.CheckgroupsMaxBytes },
		field:       func(r *Runtime) any { return &r.CheckgroupsMaxBytes },
		effective:   func(r Runtime) any { return r.CheckgroupsLimits().Bytes }},
	{Key: "controls.checkgroups-max-lines", Env: "GONN_CHECKGROUPS_MAX_LINES", Kind: Count, Default: "20000", Web: WebAtRestart,
		Description: "Most lines in a checkgroups body that is listed.",
		place:       func(c *Config) any { return &c.Controls.CheckgroupsMaxLines },
		field:       func(r *Runtime) any { return &r.CheckgroupsMaxLines },
		effective:   func(r Runtime) any { return r.CheckgroupsLimits().Lines }},
	{Key: "controls.max-pending-checkgroups-bytes", Env: "GONN_MAX_PENDING_CHECKGROUPS_BYTES", Kind: Size, Default: "64MiB", Web: WebAtRestart,
		Description: "Most bytes of group lists stored for all pending checkgroups together.",
		place:       func(c *Config) any { return &c.Controls.MaxPendingCheckgroupsBytes },
		field:       func(r *Runtime) any { return &r.MaxPendingCheckgroupsBytes },
		effective:   func(r Runtime) any { return r.PendingCheckgroupsLimit() }},
}

// Settings returns the settings table.
func Settings() []Setting {
	return append([]Setting(nil), settingsTable...)
}

// IsSetting reports whether key is in the settings table.
func IsSetting(key string) bool {
	_, ok := lookupSetting(key)
	return ok
}

// Value is a runtime setting's effective value in settings: an int for a
// count, a time.Duration for a duration, an int64 for a size and a bool for
// a boolean. It panics
// for a setting of the site configuration, which Runtime does not hold.
func (s Setting) Value(settings Runtime) any {
	if s.effective != nil {
		return s.effective(settings)
	}
	if s.field == nil {
		panic("site: setting " + s.Key + " is not a runtime setting")
	}
	switch field := s.field(&settings).(type) {
	case *int:
		return *field
	case *time.Duration:
		return *field
	case *int64:
		return *field
	case *bool:
		return *field
	}
	panic("site: setting " + s.Key + " has a field of unknown type")
}

// Lookup returns the value of a flag or variable by name, and whether it
// is set. A nil Lookup sets nothing.
type Lookup func(name string) (string, bool)

// Source is where an effective value came from.
type Source int

const (
	FromDefault Source = iota
	FromSiteYAML
	FromEnv
	FromFlag
)

// String names the source as the log line and config show give it.
func (s Source) String() string {
	switch s {
	case FromSiteYAML:
		return "site.yaml"
	case FromEnv:
		return "env"
	case FromFlag:
		return "flag"
	}
	return "default"
}

// resolve is the precedence of the sources: the setting's flag, then its
// variable, then its site.yaml key, then the default. It returns the
// value as text and its source.
//
// A typed field of the site configuration always holds a value, since Read
// fills in what site.yaml omits, so resolve counts it as from site.yaml.
// Only a flag or variable matters for those; source tells site.yaml from
// the default with the keys the file holds.
func (s Setting) resolve(cfg *Config, flags, env Lookup) (string, Source) {
	if value, source, given := s.given(flags, env); given {
		return value, source
	}
	if value, set := s.fileText(cfg); set {
		return value, FromSiteYAML
	}
	return s.Default, FromDefault
}

// given returns the value of the setting's flag, else of its variable,
// with its source, and whether either is set.
func (s Setting) given(flags, env Lookup) (string, Source, bool) {
	if flags != nil {
		if value, set := flags(s.Key); set {
			return value, FromFlag, true
		}
	}
	if env != nil {
		if value, set := env(s.Env); set {
			return value, FromEnv, true
		}
	}
	return "", FromDefault, false
}

// fileText is the setting's value in cfg in the key's syntax, and whether
// cfg sets it.
func (s Setting) fileText(cfg *Config) (string, bool) {
	switch place := s.place(cfg).(type) {
	case *Text:
		return string(*place), *place != ""
	case *string:
		return *place, true
	case *bool:
		return strconv.FormatBool(*place), true
	case *int:
		return strconv.Itoa(*place), true
	case *time.Duration:
		return place.String(), true
	}
	panic("site: setting " + s.Key + " has a place of unknown type")
}

// store puts a value parsed from text in the setting's place in cfg. A
// runtime setting keeps the text, as site.yaml would hold it.
func (s Setting) store(cfg *Config, text string, value any) {
	switch place := s.place(cfg).(type) {
	case *Text:
		*place = Text(text)
	case *string:
		*place = value.(string)
	case *bool:
		*place = value.(bool)
	case *int:
		*place = value.(int)
	case *time.Duration:
		*place = value.(time.Duration)
	}
}

// sourceName names the setting as the operator gave it in source.
func (s Setting) sourceName(source Source) string {
	switch source {
	case FromFlag:
		return s.Flag()
	case FromEnv:
		return s.Env
	}
	return s.Key + " in site.yaml"
}

// parse reads text in the setting's syntax. name is how errors refer to
// the setting.
func (s Setting) parse(name, text string) (any, error) {
	switch s.Kind {
	case Count, CountOrZero:
		n, err := strconv.Atoi(text)
		if s.Kind == CountOrZero && err == nil && n == 0 {
			return 0, nil
		}
		if err != nil || n <= 0 {
			if s.Kind == CountOrZero {
				return nil, fmt.Errorf("%s must be a positive integer, or 0 to turn it off, not %q", name, text)
			}
			return nil, fmt.Errorf("%s must be a positive integer, not %q", name, text)
		}
		return n, nil
	case Duration:
		d, err := time.ParseDuration(text)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("%s must be a positive duration such as %s, not %q", name, s.Default, text)
		}
		return d, nil
	case Size, SizeOrZero:
		if s.Kind == SizeOrZero && strings.TrimSpace(text) == "0" {
			return int64(0), nil
		}
		bytes, err := sitefile.ParseCapacity(text)
		if err != nil {
			if s.Kind == SizeOrZero {
				return nil, fmt.Errorf("%s must be a size such as %s (KiB, MiB or GiB), or 0 to turn it off, not %q", name, s.Default, text)
			}
			return nil, fmt.Errorf("%s must be a size such as %s (KiB, MiB or GiB), not %q", name, s.Default, text)
		}
		return bytes, nil
	case Bool:
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, fmt.Errorf("%s must be true or false, not %q", name, text)
		}
		return b, nil
	case String:
		if s.check != nil {
			if err := s.check(name, text); err != nil {
				return nil, err
			}
		}
		return text, nil
	case Address:
		if text == "" {
			return text, nil
		}
		if _, port, err := net.SplitHostPort(text); err != nil || !numericPort(port) {
			return nil, fmt.Errorf("%s must be host:port with a numeric port, such as %s, or empty for none, not %q", name, s.Default, text)
		}
		return text, nil
	}
	return nil, fmt.Errorf("%s has an unknown kind", name)
}

func numericPort(port string) bool {
	_, err := strconv.ParseUint(port, 10, 16)
	return err == nil
}

func checkPathIdentity(name, text string) error {
	if !article.ValidPathIdentity(text) {
		return fmt.Errorf("%s must be a Netnews site name such as news.example.net, not %q", name, text)
	}
	return nil
}

func checkMailbox(name, text string) error {
	if text == "" {
		return nil
	}
	if _, err := mail.ParseAddress(text); err != nil || strings.IndexFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) >= 0 {
		return fmt.Errorf("%s must be a mailbox such as abuse@example.net, or empty for none, not %q", name, text)
	}
	return nil
}

func checkExpiryTime(name, text string) error {
	if _, err := sitefile.ParseExpiryTime(text); err != nil {
		return fmt.Errorf("%s must be a local time as HH:MM, such as %s, not %q", name, DefaultExpiryTime, text)
	}
	return nil
}

// set stores a parsed value in its field of settings.
func (s Setting) set(settings *Runtime, value any) {
	switch field := s.field(settings).(type) {
	case *int:
		*field = value.(int)
	case *time.Duration:
		*field = value.(time.Duration)
	case *int64:
		*field = value.(int64)
	case *bool:
		*field = value.(bool)
	}
}

// RuntimeFrom returns the effective runtime settings: each from its flag,
// else its variable, else site.yaml in cfg, else the default. It refuses
// an invalid value, naming the setting as its source gives it.
func RuntimeFrom(cfg Config, flags, env Lookup) (Runtime, error) {
	settings := defaultRuntime()
	for _, setting := range runtimeTable {
		text, source := setting.resolve(&cfg, flags, env)
		if source == FromDefault {
			continue
		}
		value, err := setting.parse(setting.sourceName(source), text)
		if err != nil {
			return Runtime{}, err
		}
		setting.set(&settings, value)
	}
	return settings, nil
}

// Effective returns the effective site configuration: file, the
// configuration as site.yaml holds it, with each setting that a flag or a
// variable gives replaced by that value. It refuses an invalid value,
// naming the setting as its source gives it, and a result that Validate
// refuses. file is not changed, so a caller that saves site.yaml saves file
// and never a value from a flag or variable.
func Effective(file Config, flags, env Lookup) (Config, error) {
	cfg := file
	for _, setting := range settingsTable {
		text, source := setting.resolve(&cfg, flags, env)
		if source != FromFlag && source != FromEnv {
			continue
		}
		value, err := setting.parse(setting.sourceName(source), text)
		if err != nil {
			return Config{}, err
		}
		setting.store(&cfg, text, value)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Override names the flag or variable that gives the setting key, which
// then beats site.yaml, or returns "" when neither does.
func Override(key string, flags, env Lookup) string {
	setting, ok := lookupSetting(key)
	if !ok {
		return ""
	}
	_, source := setting.resolve(&Config{}, flags, env)
	if source == FromFlag || source == FromEnv {
		return setting.sourceName(source)
	}
	return ""
}

// KeepRestartOnly returns next, the effective configuration a reload
// read, with the value of each restart-only setting taken from running,
// the effective configuration in use. kept names, in table order, the
// restart-only settings whose value next would change: those a reload
// keeps until the next start. Both are effective configurations, so a
// setting a flag or variable gives has the same value in both and is
// never named. A different text for the same value is no change.
func KeepRestartOnly(running, next Config) (cfg Config, kept []string, err error) {
	runningSettings, err := RuntimeFrom(running, nil, nil)
	if err != nil {
		return Config{}, nil, err
	}
	nextSettings, err := RuntimeFrom(next, nil, nil)
	if err != nil {
		return Config{}, nil, err
	}
	cfg = next
	for _, setting := range settingsTable {
		if setting.Reload {
			continue
		}
		var changed bool
		if setting.field != nil {
			changed = setting.Value(runningSettings) != setting.Value(nextSettings)
		} else {
			before, _ := setting.fileText(&running)
			after, _ := setting.fileText(&next)
			changed = before != after
		}
		if changed {
			kept = append(kept, setting.Key)
		}
		setting.copyPlace(&cfg, &running)
	}
	return cfg, kept, nil
}

// copyPlace sets the setting's place in dst to its value in src.
func (s Setting) copyPlace(dst, src *Config) {
	switch place := s.place(dst).(type) {
	case *Text:
		*place = *s.place(src).(*Text)
	case *string:
		*place = *s.place(src).(*string)
	case *bool:
		*place = *s.place(src).(*bool)
	case *int:
		*place = *s.place(src).(*int)
	case *time.Duration:
		*place = *s.place(src).(*time.Duration)
	default:
		panic("site: setting " + s.Key + " has a place of unknown type")
	}
}

// removedKeys are the keys of earlier site.yaml formats that no setting
// has any more, each with the key that replaced it. The listener keys of the
// transit and reader services became the one NNTP listener pair, and gonn checks
// signatures without GnuPG.
var removedKeys = map[string]string{
	"transit.enabled":      "nntp.enabled",
	"transit.implicit-tls": "nntp.implicit-tls",
	"transit.starttls":     "nntp.starttls",
	"reader.implicit-tls":  "nntp.implicit-tls",
	"reader.starttls":      "nntp.starttls",
	"controls.gpg":         "controls.check-signatures",
}

// removedKey refuses key if it is one of removedKeys, naming its
// replacement.
func removedKey(key string) error {
	if replacement, ok := removedKeys[key]; ok {
		return fmt.Errorf("%s is no longer a setting; %s replaces it", key, replacement)
	}
	return nil
}

// refuseRemovedKeys refuses a site.yaml that holds one of removedKeys,
// naming the first in the order of the keys' names. A migration of an
// older format would run before it, on the same document.
func refuseRemovedKeys(keys Keys) error {
	for _, key := range slices.Sorted(maps.Keys(removedKeys)) {
		if keys.Has(key) {
			return removedKey(key)
		}
	}
	return nil
}

// lookupSetting finds the table entry of key.
func lookupSetting(key string) (Setting, bool) {
	for _, setting := range settingsTable {
		if setting.Key == key {
			return setting, true
		}
	}
	return Setting{}, false
}

// validateRuntime checks every runtime setting that cfg sets.
func (cfg *Config) validateRuntime() error {
	for _, setting := range runtimeTable {
		if text, set := setting.fileText(cfg); set {
			if _, err := setting.parse(setting.Key, text); err != nil {
				return err
			}
		}
	}
	return nil
}

// Text is a setting's value as site.yaml holds it, before the settings table
// parses it. Empty means not set.
type Text string

// UnmarshalYAML takes any single value.
func (t *Text) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.Value == "" {
		return fmt.Errorf("line %d: want a single value", node.Line)
	}
	*t = Text(node.Value)
	return nil
}

// MarshalYAML writes the value as given, unquoted where YAML allows.
func (t Text) MarshalYAML() (any, error) {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: string(t)}, nil
}

// LogArgs are the effective settings as slog key-value pairs, named by
// their variable without GONN_, for the daemon's runtime-settings line.
func (r Runtime) LogArgs() []any {
	args := make([]any, 0, 2*len(runtimeTable))
	for _, setting := range runtimeTable {
		name := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(setting.Env, "GONN_"), "_", "-"))
		args = append(args, name, setting.Value(r))
	}
	return args
}
