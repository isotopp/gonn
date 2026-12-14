package site

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gonn/internal/sitefile"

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
	}
	return "unknown"
}

// Setting is one entry of the settings table: a runtime setting with its
// site.yaml key, variable and serve flag.
type Setting struct {
	// Key is the dotted site.yaml key, such as sync.interval. The serve
	// flag has the same name.
	Key string
	// Env is the environment variable, such as GONN_SYNC_INTERVAL.
	Env  string
	Kind Kind
	// Default is the built-in value in the key's syntax. It is empty when
	// the default follows from other values; Description says how.
	Default string
	// Description is one line for the docs and the flag's help.
	Description string
	// Reload reports whether gonn reload applies a change. When false, the
	// setting takes effect at the next start.
	Reload bool

	// text is the setting's place in site.yaml.
	text func(*Config) *Text
	// field is the Runtime field the value goes to: an *int for a count,
	// a *time.Duration for a duration and an *int64 for a size.
	field func(*Runtime) any
	// effective, when set, is the value in use when the field is zero.
	effective func(Runtime) any
}

// Flag is the setting's serve flag, such as --sync.interval.
func (s Setting) Flag() string {
	return "--" + s.Key
}

// settingsTable lists every setting, in the order of the runtime-settings
// log line.
var settingsTable = []Setting{
	{Key: "concurrency.threads", Env: "GONN_THREADS", Kind: Count,
		Description: "OS threads running Go code (GOMAXPROCS); defaults to the CPU count or the container's CPU limit.",
		text:        func(c *Config) *Text { return &c.Concurrency.Threads },
		field:       func(r *Runtime) any { return &r.Threads }},
	{Key: "concurrency.ingest-workers", Env: "GONN_INGEST_WORKERS", Kind: Count,
		Description: "Articles being filed at once across all transit sessions; defaults to 8 per thread.",
		text:        func(c *Config) *Text { return &c.Concurrency.IngestWorkers },
		field:       func(r *Runtime) any { return &r.IngestWorkers }},
	{Key: "concurrency.max-sessions", Env: "GONN_MAX_SESSIONS", Kind: Count, Default: "128",
		Description: "Concurrent NNTP sessions per service.",
		text:        func(c *Config) *Text { return &c.Concurrency.MaxSessions },
		field:       func(r *Runtime) any { return &r.MaxSessions }},
	{Key: "login.max-sessions-per-address", Env: "GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS", Kind: Count, Default: "8",
		Description: "Concurrent NNTP sessions per service from one address (IPv6 by /64) that have not logged in.",
		text:        func(c *Config) *Text { return &c.Login.MaxSessionsPerAddress },
		field:       func(r *Runtime) any { return &r.MaxLoginSessionsPerAddress },
		effective:   func(r Runtime) any { return r.LoginSessionsPerAddress() }},
	{Key: "concurrency.metadata-readers", Env: "GONN_METADATA_READERS", Kind: Count,
		Description: "Metadata database connections for queries beside the writer; defaults to the thread count.",
		text:        func(c *Config) *Text { return &c.Concurrency.MetadataReaders },
		field:       func(r *Runtime) any { return &r.MetadataReaders }},
	{Key: "concurrency.write-batch", Env: "GONN_WRITE_BATCH", Kind: Count, Default: "256",
		Description: "Most article filings, or queue appends for one peer, that share one database transaction.",
		text:        func(c *Config) *Text { return &c.Concurrency.WriteBatch },
		field:       func(r *Runtime) any { return &r.WriteBatch }},
	{Key: "transit.outbound-window", Env: "GONN_OUTBOUND_WINDOW", Kind: Count, Default: "256",
		Description: "Most CHECK commands awaiting a reply on each streaming downstream.",
		text:        func(c *Config) *Text { return &c.Transit.OutboundWindow },
		field:       func(r *Runtime) any { return &r.OutboundWindow }},
	{Key: "sync.interval", Env: "GONN_SYNC_INTERVAL", Kind: Duration, Default: "1s",
		Description: "Time between sync rounds.",
		text:        func(c *Config) *Text { return &c.Sync.Interval },
		field:       func(r *Runtime) any { return &r.Spool.SyncInterval }},
	{Key: "sync.bytes", Env: "GONN_SYNC_BYTES", Kind: Size, Default: "64MiB",
		Description: "Bytes written to one cycbuff since its last sync that start a round early.",
		text:        func(c *Config) *Text { return &c.Sync.Bytes },
		field:       func(r *Runtime) any { return &r.Spool.SyncBytes }},
	{Key: "sync.spool-reserve", Env: "GONN_SPOOL_RESERVE", Kind: Size, Default: "64MiB",
		Description: "Positions reserved ahead of the write position by each cursor update, at most a sixteenth of each buffer.",
		text:        func(c *Config) *Text { return &c.Sync.SpoolReserve },
		field:       func(r *Runtime) any { return &r.Spool.Reserve }},
	{Key: "metrics.storage-interval", Env: "GONN_STORAGE_METRICS_INTERVAL", Kind: Duration, Default: "1m",
		Description: "How often the article count of each cycbuff in gonn stats is refreshed.",
		text:        func(c *Config) *Text { return &c.Metrics.StorageInterval },
		field:       func(r *Runtime) any { return &r.StorageMetricsInterval },
		effective:   func(r Runtime) any { return r.StorageMetricsPeriod() }},
	{Key: "disk.min-free", Env: "GONN_MIN_FREE", Kind: SizeOrZero, Default: "1GiB",
		Description: "Free space below which admission pauses; 0 turns the check off.",
		text:        func(c *Config) *Text { return &c.Disk.MinFree },
		field:       func(r *Runtime) any { return &r.MinFree }},
	{Key: "login.window", Env: "GONN_LOGIN_WINDOW", Kind: Duration, Default: "10m",
		Description: "How long a login failure count lasts after its latest failure.",
		text:        func(c *Config) *Text { return &c.Login.Window },
		field:       func(r *Runtime) any { return &r.Login.Window }},
	{Key: "login.delay-after", Env: "GONN_LOGIN_DELAY_AFTER", Kind: Count, Default: "5",
		Description: "Failures of an address or a name after which each further login attempt waits.",
		text:        func(c *Config) *Text { return &c.Login.DelayAfter },
		field:       func(r *Runtime) any { return &r.Login.DelayAfter }},
	{Key: "login.max-delay", Env: "GONN_LOGIN_MAX_DELAY", Kind: Duration, Default: "30s",
		Description: "Longest wait before a login attempt.",
		text:        func(c *Config) *Text { return &c.Login.MaxDelay },
		field:       func(r *Runtime) any { return &r.Login.MaxDelay }},
	{Key: "login.lockout-after", Env: "GONN_LOGIN_LOCKOUT_AFTER", Kind: CountOrZero, Default: "20",
		Description: "Failures of an address that lock it out; 0 turns the lockout off.",
		text:        func(c *Config) *Text { return &c.Login.LockoutAfter },
		field:       func(r *Runtime) any { return &r.Login.LockoutAfter }},
	{Key: "login.lockout", Env: "GONN_LOGIN_LOCKOUT", Kind: Duration, Default: "15m",
		Description: "How long an address stays locked out.",
		text:        func(c *Config) *Text { return &c.Login.Lockout },
		field:       func(r *Runtime) any { return &r.Login.Lockout }},
	{Key: "controls.max-pending", Env: "GONN_MAX_PENDING_CONTROLS", Kind: Count, Default: "10000",
		Description: "Most newgroup, rmgroup and checkgroups control messages pending review.",
		text:        func(c *Config) *Text { return &c.Controls.MaxPending },
		field:       func(r *Runtime) any { return &r.MaxPendingControls },
		effective:   func(r Runtime) any { return r.PendingControlLimit() }},
	{Key: "controls.checkgroups-max-bytes", Env: "GONN_CHECKGROUPS_MAX_BYTES", Kind: Size, Default: "1MiB",
		Description: "Largest checkgroups body that is listed.",
		text:        func(c *Config) *Text { return &c.Controls.CheckgroupsMaxBytes },
		field:       func(r *Runtime) any { return &r.CheckgroupsMaxBytes },
		effective:   func(r Runtime) any { return r.CheckgroupsLimits().Bytes }},
	{Key: "controls.checkgroups-max-lines", Env: "GONN_CHECKGROUPS_MAX_LINES", Kind: Count, Default: "20000",
		Description: "Most lines in a checkgroups body that is listed.",
		text:        func(c *Config) *Text { return &c.Controls.CheckgroupsMaxLines },
		field:       func(r *Runtime) any { return &r.CheckgroupsMaxLines },
		effective:   func(r Runtime) any { return r.CheckgroupsLimits().Lines }},
	{Key: "controls.max-pending-checkgroups-bytes", Env: "GONN_MAX_PENDING_CHECKGROUPS_BYTES", Kind: Size, Default: "64MiB",
		Description: "Most bytes of group lists stored for all pending checkgroups together.",
		text:        func(c *Config) *Text { return &c.Controls.MaxPendingCheckgroupsBytes },
		field:       func(r *Runtime) any { return &r.MaxPendingCheckgroupsBytes },
		effective:   func(r Runtime) any { return r.PendingCheckgroupsLimit() }},
}

// Settings returns the settings table.
func Settings() []Setting {
	return append([]Setting(nil), settingsTable...)
}

// Value is the setting's effective value in settings: an int for a count,
// a time.Duration for a duration and an int64 for a size.
func (s Setting) Value(settings Runtime) any {
	if s.effective != nil {
		return s.effective(settings)
	}
	switch field := s.field(&settings).(type) {
	case *int:
		return *field
	case *time.Duration:
		return *field
	case *int64:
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
func (s Setting) resolve(cfg *Config, flags, env Lookup) (string, Source) {
	if flags != nil {
		if value, set := flags(s.Key); set {
			return value, FromFlag
		}
	}
	if env != nil {
		if value, set := env(s.Env); set {
			return value, FromEnv
		}
	}
	if value := *s.text(cfg); value != "" {
		return string(value), FromSiteYAML
	}
	return s.Default, FromDefault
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
	}
	return nil, fmt.Errorf("%s has an unknown kind", name)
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
	}
}

// RuntimeFrom returns the effective runtime settings: each from its flag,
// else its variable, else site.yaml in cfg, else the default. It refuses
// an invalid value, naming the setting as its source gives it.
func RuntimeFrom(cfg Config, flags, env Lookup) (Runtime, error) {
	settings := defaultRuntime()
	for _, setting := range settingsTable {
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

// validateRuntime checks every runtime setting that cfg sets.
func (cfg *Config) validateRuntime() error {
	for _, setting := range settingsTable {
		if text := *setting.text(cfg); text != "" {
			if _, err := setting.parse(setting.Key, string(text)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Text is a runtime setting's value as site.yaml holds it, before the
// settings table parses it. Empty means not set.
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
	args := make([]any, 0, 2*len(settingsTable))
	for _, setting := range settingsTable {
		name := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(setting.Env, "GONN_"), "_", "-"))
		args = append(args, name, setting.Value(r))
	}
	return args
}
