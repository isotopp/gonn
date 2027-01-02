// Package site holds the site configuration: the site.yaml file, its defaults
// and validation, creating a new site, loading the site certificate, and the
// runtime settings taken from the environment at daemon start.
package site

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spool"

	"go.yaml.in/yaml/v3"
)

const (
	// File is the name of the site configuration in the site directory.
	File = "site.yaml"
	// storageFile lists the buffers. The package storage, which reads it, is
	// above this one.
	storageFile = "storage.yaml"
)

// newBuffer is a buffer of a new site, in a metabuf of its own.
type newBuffer struct {
	name  string
	bytes int64
}

// newBuffers are the buffers Init makes. The tests make smaller ones.
var newBuffers = []newBuffer{{"default", 1 << 30}, {groups.Junk, JunkBufferBytes}, {groups.Spam, SpamBufferBytes}}

// Config is the site configuration as site.yaml holds it.
type Config struct {
	PathIdentity     string          `yaml:"path-identity"`
	MailComplaintsTo string          `yaml:"mail-complaints-to,omitempty"`
	NNTP             NNTPSettings    `yaml:"nntp"`
	Transit          TransitSettings `yaml:"transit,omitempty"`
	Reader           ReaderSettings  `yaml:"reader"`
	Web              WebSettings     `yaml:"web"`
	Search           SearchSettings  `yaml:"search"`
	Metrics          MetricsSettings `yaml:"metrics"`
	Articles         ArticleSettings `yaml:"articles"`
	// Spam are the settings of the spam filter.
	Spam  spamfilter.Settings `yaml:"spam"`
	TLS   TLSSettings         `yaml:"tls"`
	Paths DataPaths           `yaml:"paths"`

	// The runtime settings of the settings table (table.go) that have
	// their own sections. Each is read at start; a site without them keeps
	// the defaults.
	Concurrency ConcurrencySettings `yaml:"concurrency,omitempty"`
	Sync        SyncSettings        `yaml:"sync,omitempty"`
	Disk        DiskSettings        `yaml:"disk,omitempty"`
	Metadata    MetadataSettings    `yaml:"metadata,omitempty"`
	Controls    ControlSettings     `yaml:"controls"`
	Login       LoginSettings       `yaml:"login,omitempty"`

	// Mail is part of the site configuration; reload applies it.
	Mail MailSettings `yaml:"mail,omitempty"`
}

// TransitSettings are the settings of transit mode: the outbound window, a
// runtime setting.
type TransitSettings struct {
	OutboundWindow Text `yaml:"outbound-window,omitempty"`
}

// ReaderSettings are the settings of reader mode: whether MODE READER
// switches a session to it, and the post limits of an account that has none
// of its own. Zero is no limit, so a site.yaml without them is read with
// their defaults filled in.
type ReaderSettings struct {
	Enabled               bool `yaml:"enabled"`
	PostsPerHour          int  `yaml:"posts-per-hour"`
	ModeratedPostsPerHour int  `yaml:"moderated-posts-per-hour"`
	// MaxSessionsPerAccount is how many NNTP sessions one account may have.
	// Zero selects DefaultSessionsPerReader.
	MaxSessionsPerAccount int `yaml:"max-sessions-per-account,omitempty"`
}

// ConcurrencySettings are the runtime settings that size the daemon's
// threads, sessions and commits.
type ConcurrencySettings struct {
	Threads       Text `yaml:"threads,omitempty"`
	IngestWorkers Text `yaml:"ingest-workers,omitempty"`
	MaxSessions   Text `yaml:"max-sessions,omitempty"`
	WriteBatch    Text `yaml:"write-batch,omitempty"`
}

// SyncSettings are the runtime settings of the sync rounds and the buffer
// cursor reservation.
type SyncSettings struct {
	Interval     Text `yaml:"interval,omitempty"`
	Bytes        Text `yaml:"bytes,omitempty"`
	SpoolReserve Text `yaml:"spool-reserve,omitempty"`
}

// DiskSettings are the runtime settings of the free-space check.
type DiskSettings struct {
	MinFree Text `yaml:"min-free,omitempty"`
}

// MetadataSettings are the runtime settings of the metadata database and the
// article store.
type MetadataSettings struct {
	CheckAtStart Text `yaml:"check-at-start,omitempty"`
	ArticleCache Text `yaml:"article-cache,omitempty"`
}

// ControlSettings switch the check of the signatures of control messages, and
// are the runtime settings that bound those pending review.
type ControlSettings struct {
	// CheckSignatures is a setting of the site configuration, which reload
	// applies. It is on by default, so a site.yaml without the key is read with
	// it on.
	CheckSignatures            bool `yaml:"check-signatures"`
	MaxPending                 Text `yaml:"max-pending,omitempty"`
	CheckgroupsMaxBytes        Text `yaml:"checkgroups-max-bytes,omitempty"`
	CheckgroupsMaxLines        Text `yaml:"checkgroups-max-lines,omitempty"`
	MaxPendingCheckgroupsBytes Text `yaml:"max-pending-checkgroups-bytes,omitempty"`
}

// LoginSettings are the runtime settings of the login failure counter and
// the sessions that have not logged in.
type LoginSettings struct {
	// Deadline is how long an NNTP session may take from its accept to a
	// successful login, a setting of the site configuration that reload
	// applies to sessions accepted after it. Zero selects
	// DefaultLoginDeadline; LoginDeadline returns the value in use.
	Deadline              time.Duration `yaml:"deadline,omitempty"`
	MaxSessionsPerAddress Text          `yaml:"max-sessions-per-address,omitempty"`
	Window                Text          `yaml:"window,omitempty"`
	DelayAfter            Text          `yaml:"delay-after,omitempty"`
	MaxDelay              Text          `yaml:"max-delay,omitempty"`
	LockoutAfter          Text          `yaml:"lockout-after,omitempty"`
	Lockout               Text          `yaml:"lockout,omitempty"`
}

// LoginDeadline is the NNTP login deadline in use.
func (l LoginSettings) LoginDeadline() time.Duration {
	if l.Deadline > 0 {
		return l.Deadline
	}
	return DefaultLoginDeadline
}

// LoginWaitTime is the web login's wait for a hashing slot in use.
func (w WebSettings) LoginWaitTime() time.Duration {
	if w.LoginWait > 0 {
		return w.LoginWait
	}
	return DefaultLoginWait
}

// ConnectionsPerAddress is the limit in use for the web connections of one address.
func (w WebSettings) ConnectionsPerAddress() int {
	if w.MaxConnectionsPerAddress > 0 {
		return w.MaxConnectionsPerAddress
	}
	return DefaultWebConnectionsPerAddress
}

// NNTPSettings are the listeners of the NNTP service, which peers and
// readers share.
type NNTPSettings struct {
	Enabled  bool   `yaml:"enabled"`
	Implicit string `yaml:"implicit-tls"`
	StartTLS string `yaml:"starttls"`
}

// ArticleSettings limit and expire the articles the site accepts.
type ArticleSettings struct {
	MaxBytes              int           `yaml:"max-bytes"`
	HistoryWindow         time.Duration `yaml:"history-window"`
	ExpireAt              string        `yaml:"expire-at"`
	CrosspostLimit        int           `yaml:"crosspost-limit"`
	OwnerWithdrawalWindow time.Duration `yaml:"owner-withdrawal-window"`
	// Junk files articles that name no carried group in the group junk. It has
	// no effect without a metabuf for that (storage.Snapshot.JunkOff).
	Junk bool `yaml:"junk"`
	// StrictCancels keeps articles without a Cancel-Lock from being withdrawn.
	StrictCancels bool `yaml:"strict-cancels"`
}

// DefaultArticleSettings returns the article settings a site has when
// site.yaml sets none.
func DefaultArticleSettings() ArticleSettings {
	return ArticleSettings{
		MaxBytes: 128 << 10, HistoryWindow: 90 * 24 * time.Hour, ExpireAt: DefaultExpiryTime,
		CrosspostLimit: 5, OwnerWithdrawalWindow: 30 * 24 * time.Hour,
	}
}

// WebSettings are the HTTPS listener and the web apps it serves.
type WebSettings struct {
	Enabled bool   `yaml:"enabled"`
	Address string `yaml:"address"`
	// Peers switches the peers' app and its subscription API, Readers the
	// newsreader, and Admin the web admin interface. The peers' app is on
	// by default, so a site.yaml without the key is read with it on.
	Peers   bool `yaml:"peers"`
	Readers bool `yaml:"readers"`
	Admin   bool `yaml:"admin"`
	// ShowVersion puts the version of gonn on the welcome page, which needs no
	// login. It is on by default, as Peers is.
	ShowVersion bool `yaml:"show-version"`
	// LoginWait is how long a login waits for a hashing slot
	// before it gets 503. Zero selects DefaultLoginWait; LoginWaitTime
	// returns the value in use.
	LoginWait time.Duration `yaml:"login-wait,omitempty"`
	// MaxConnectionsPerAddress is how many connections one address may have
	// open. Zero selects DefaultWebConnectionsPerAddress;
	// ConnectionsPerAddress returns the value in use.
	MaxConnectionsPerAddress int `yaml:"max-connections-per-address,omitempty"`
	// TrustedProxies are the reverse proxies whose X-Forwarded-For header
	// gives a client's address, as ParseProxies reads them.
	TrustedProxies string `yaml:"trusted-proxies,omitempty"`
}

// SearchSettings switch the header file, which searches read. It is on by
// default, so a site.yaml without the key is read with it on.
type SearchSettings struct {
	Enabled bool `yaml:"enabled"`
}

// MetricsSettings expose counters in the Prometheus text format. TokenFile
// enables GET /metrics on the management HTTPS listener for requests that
// present its token as a bearer token. Enabled starts a separate listener
// that serves the same metrics over plain HTTP without authentication.
type MetricsSettings struct {
	TokenFile string `yaml:"token-file,omitempty"`
	Enabled   bool   `yaml:"enabled"`
	Address   string `yaml:"address"`
	// StorageInterval is a runtime setting (metrics.storage-interval).
	StorageInterval Text `yaml:"storage-interval,omitempty"`
}

// TLSSettings name the site certificate and key files, relative to the site.
type TLSSettings struct {
	Certificate string `yaml:"certificate"`
	Key         string `yaml:"key"`
}

// DataPaths name the site's data directories and control socket, relative
// to the site. Changing them requires a restart.
type DataPaths struct {
	// Storage is the directory of all data: the buffers, the article store,
	// the metadata database, the header file, the queues of the peers and the
	// databases of the web readers.
	Storage string `yaml:"storage"`
	Peers   string `yaml:"peers"`
	// NNRP is the directory of the reader service: accounts, message of
	// the day and moderators list.
	NNRP    string `yaml:"nnrp"`
	Control string `yaml:"control-socket"`
}

// defaultConfig returns the configuration Init writes for a new site. The
// group junk is on there, since Init makes its buffer; a site.yaml without the
// key leaves it off, as an older site has no such buffer.
func defaultConfig() Config {
	articles := DefaultArticleSettings()
	articles.Junk = true
	return Config{
		PathIdentity: "gonn",
		NNTP:         NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1563", StartTLS: "127.0.0.1:1119"},
		Reader:       ReaderSettings{PostsPerHour: DefaultPostsPerHour, ModeratedPostsPerHour: DefaultModeratedPostsPerHour},
		Search:       SearchSettings{Enabled: true},
		Controls:     ControlSettings{CheckSignatures: true},
		Web:          WebSettings{Address: "127.0.0.1:8443", Peers: true, ShowVersion: true},
		Metrics:      MetricsSettings{Address: "127.0.0.1:9564"},
		Articles:     articles,
		Spam:         spamfilter.DefaultSettings(),
		TLS:          TLSSettings{Certificate: "tls/cert.pem", Key: "tls/key.pem"},
		Paths:        DataPaths{Storage: "storage", Peers: "peers", NNRP: "nnrp", Control: DefaultControlPath},
	}
}

// Init creates a site in the directory site: the TLS certificate, unless
// cert and key name existing files, the storage directory with a default
// cycbuff and one each for the groups junk and spam, storage.yaml, the peers and nnrp directories, the moderators list of INN's
// sample, the keys that come with gonn for signed control messages,
// and site.yaml last, which shows the settings it leaves out as
// commented-out defaults. The storage directory is storage, which counts
// from the current directory and may exist if it is empty, or "storage" in
// the site if that is "". Init fails if the site already exists, and
// removes what it created when it fails.
func Init(site, storage, cert, key string) (err error) {
	if (cert == "") != (key == "") {
		return errors.New("--tls-cert and --tls-key must be provided together")
	}
	cfg := defaultConfig()
	if cert != "" {
		if cfg.TLS.Certificate, err = filepath.Abs(cert); err != nil {
			return err
		}
		if cfg.TLS.Key, err = filepath.Abs(key); err != nil {
			return err
		}
		if _, err = cfg.LoadCertificate(site); err != nil {
			return err
		}
	}
	makeStorage := true
	if storage != "" {
		// The storage directory of an existing site is not empty either, but
		// that is not what is wrong.
		if err := checkNoSite(sitefile.Path(site, File)); err != nil {
			return err
		}
		if cfg.Paths.Storage, err = filepath.Abs(storage); err != nil {
			return err
		}
		if makeStorage, err = checkStorage(site, cfg.Paths.Storage); err != nil {
			return err
		}
	}
	siteDirs, err := makeDirs(filepath.Clean(site))
	defer func() {
		if err != nil {
			// Remove takes only an empty directory, so what another init put
			// there stays.
			for i := len(siteDirs) - 1; i >= 0; i-- {
				_ = os.Remove(siteDirs[i])
			}
		}
	}()
	if err != nil {
		return err
	}

	lock := sitefile.Path(site, ".init.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("reserve site for initialization: %w", err)
	}
	defer os.Remove(lock)

	filename := sitefile.Path(site, File)
	if err := checkNoSite(filename); err != nil {
		return err
	}

	var created []string
	defer func() {
		if err != nil {
			for i := len(created) - 1; i >= 0; i-- {
				_ = os.RemoveAll(created[i])
			}
		}
	}()
	makeDir := func(name string) error {
		dir := sitefile.Path(site, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		created = append(created, dir)
		return nil
	}
	if cert == "" {
		if err := makeDir(filepath.Dir(cfg.TLS.Certificate)); err != nil {
			return err
		}
		if err := GenerateCertificate(site, cfg.TLS); err != nil {
			return err
		}
	}
	storageDir := sitefile.Path(site, cfg.Paths.Storage)
	if makeStorage {
		if err := makeDir(cfg.Paths.Storage); err != nil {
			return err
		}
	}
	for _, buffer := range newBuffers {
		file := filepath.Join(storageDir, buffer.name+".cycbuff")
		if err := spool.Create(file, buffer.bytes); err != nil {
			return err
		}
		created = append(created, file)
	}
	// Sync the entries of the buffers and of a storage directory elsewhere,
	// so a storage.yaml that survives a power loss names buffers that did too.
	if err := sitefile.SyncDirectory(storageDir); err != nil {
		return err
	}
	if storage != "" && makeStorage {
		if err := sitefile.SyncDirectory(filepath.Dir(storageDir)); err != nil {
			return err
		}
	}
	if err := makeDir(cfg.Paths.Peers); err != nil {
		return err
	}
	if err := makeDir(cfg.Paths.NNRP); err != nil {
		return err
	}
	// Removed with the nnrp directory if init fails.
	if err := sitefile.ReplaceFile(sitefile.Path(site, filepath.Join(cfg.Paths.NNRP, moderators.File)), []byte(moderators.Default)); err != nil {
		return err
	}

	for _, name := range []string{controlkeys.KeyringFile, controlkeys.SettingsFile} {
		file := sitefile.Path(site, name)
		if _, err := os.Lstat(file); err == nil {
			return fmt.Errorf("%s is there already", file)
		}
		created = append(created, file)
	}
	if _, _, err := (controlkeys.Set{}).InstallDefaults(site); err != nil {
		return err
	}
	storageConfig := sitefile.Path(site, storageFile)
	if _, err := os.Lstat(storageConfig); err == nil {
		return fmt.Errorf("%s is there already", storageConfig)
	}
	created = append(created, storageConfig)
	if err := sitefile.ReplaceYAML(storageConfig, newStorage()); err != nil {
		return err
	}

	// Publish the configuration last so serve sees only a complete site.
	data, err := initYAML(cfg)
	if err != nil {
		return err
	}
	// ReplaceFile also syncs the site directory, so site.yaml is there after
	// a power loss. If only that sync fails, the file is there and must go.
	created = append(created, filename)
	return sitefile.ReplaceFile(filename, data)
}

// newStorage is the storage.yaml of a new site: newBuffers, and one rule that
// sends every carried group to the first of them. The own groups need no rule.
func newStorage() any {
	type buffer struct{ Name, Size string }
	type metabuf struct {
		Name    string
		Members []string
	}
	type rule struct{ Name, Groups, To string }
	var file struct {
		Buffers  []buffer
		Metabufs []metabuf
		Rules    []rule
	}
	for _, b := range newBuffers {
		file.Buffers = append(file.Buffers, buffer{b.name, sitefile.FormatCapacity(b.bytes)})
		file.Metabufs = append(file.Metabufs, metabuf{b.name, []string{b.name}})
	}
	file.Rules = []rule{{"default", "*", newBuffers[0].name}}
	return file
}

// checkNoSite checks that filename, the site.yaml of a new site, is missing.
func checkNoSite(filename string) error {
	if _, err := os.Lstat(filename); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("site already initialized at %s", filename)
	}
	return nil
}

// makeDirs makes dir and the missing directories above it, and returns those
// it made, the uppermost first, also when it fails.
func makeDirs(dir string) (made []string, err error) {
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil, nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		if made, err = makeDirs(parent); err != nil {
			return made, err
		}
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return made, err
	}
	return append(made, dir), nil
}

// checkStorage checks that dir can be the storage directory of a new site,
// and reports whether it is missing and must be made. It may be there if it
// is empty, for example as a mount point. The directory above it must be
// there, since without it the filesystem is probably not mounted.
func checkStorage(site, dir string) (missing bool, err error) {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(dir); err == nil {
			return false, fmt.Errorf("storage directory %s is a link to nothing", dir)
		}
		parent := filepath.Dir(dir)
		above, err := os.Stat(parent)
		if errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("cannot make storage directory %s: %s does not exist; its filesystem may not be mounted", dir, parent)
		}
		if err != nil {
			return false, fmt.Errorf("storage directory: %w", err)
		}
		// Neither directory may exist yet, so compare where they would be.
		if site, err = filepath.Abs(site); err != nil {
			return false, err
		}
		if siteAbove, err := os.Stat(filepath.Dir(site)); err == nil && os.SameFile(above, siteAbove) && filepath.Base(dir) == filepath.Base(site) {
			return false, fmt.Errorf("storage directory %s is the site directory", dir)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("storage directory: %w", err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("storage directory %s is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, fmt.Errorf("storage directory: %w", err)
	}
	if len(entries) > 0 {
		return false, fmt.Errorf("storage directory %s is not empty: it holds %q", dir, entries[0].Name())
	}
	if siteInfo, err := os.Stat(site); err == nil && os.SameFile(info, siteInfo) {
		return false, fmt.Errorf("storage directory %s is the site directory", dir)
	}
	return false, nil
}

// Read loads and validates site.yaml from the site directory. Unknown keys
// are refused, and settings it omits keep their defaults.
func Read(site string) (Config, error) {
	cfg, _, err := ReadKeys(site)
	return cfg, err
}

// ReadKeys is Read, and also returns the keys site.yaml holds, so that a
// key set to its default can be told from one the file omits. A file of an
// older version is read as if it had been migrated (Migrate), and is not
// written; the keys are those of the migrated file.
func ReadKeys(site string) (Config, Keys, error) {
	file, err := readSiteFile(site)
	return file.cfg, file.keys, err
}

// siteFile is site.yaml as read, migrated in memory to CurrentVersion.
type siteFile struct {
	name string
	cfg  Config
	keys Keys
	// original is the file as read, and data the migrated file, the same
	// when from is CurrentVersion.
	original, data []byte
	from           int
	changes        []string
}

// readSiteFile reads site.yaml in the directory site, migrates it in
// memory and decodes and validates the result.
func readSiteFile(site string) (siteFile, error) {
	file, document, err := loadSiteFile(site)
	if err != nil {
		return file, err
	}
	return file, file.decode(document)
}

// loadSiteFile reads site.yaml in the directory site and migrates it in
// memory, without decoding the result.
func loadSiteFile(site string) (siteFile, *yaml.Node, error) {
	file := siteFile{name: sitefile.Path(site, File), cfg: Config{
		PathIdentity: "gonn", Articles: DefaultArticleSettings(), Spam: spamfilter.DefaultSettings(),
		Reader: ReaderSettings{PostsPerHour: DefaultPostsPerHour, ModeratedPostsPerHour: DefaultModeratedPostsPerHour},
		Search: SearchSettings{Enabled: true}, Controls: ControlSettings{CheckSignatures: true},
		Web: WebSettings{Peers: true, ShowVersion: true},
	}}
	filename := file.name
	data, err := os.ReadFile(filename)
	if err != nil {
		return file, nil, err
	}
	file.original, file.data = data, data
	// The migration works on the first document; a second is refused
	// before it, since the migrated file would hold only the first.
	documents := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := documents.Decode(&document); err != nil && !errors.Is(err, io.EOF) {
		return file, nil, fmt.Errorf("%s: %w", filename, err)
	}
	var second yaml.Node
	if err := documents.Decode(&second); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected one YAML document")
		}
		return file, nil, fmt.Errorf("%s: %w", filename, err)
	}
	if file.from, file.changes, err = migrateDocument(&document); err != nil {
		return file, nil, fmt.Errorf("%s: %w", filename, err)
	}
	if file.from < CurrentVersion {
		if file.data, err = sitefile.MarshalYAML(&document); err != nil {
			return file, nil, fmt.Errorf("%s: %w", filename, err)
		}
	}
	return file, &document, nil
}

// decode decodes and validates the migrated document of the file.
func (file *siteFile) decode(document *yaml.Node) error {
	filename := file.name
	keys := keysOf(document)
	// A current file with a removed key is refused; the migration of an
	// older one has replaced them.
	if err := refuseRemovedKeys(keys); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(file.data))
	dec.KnownFields(true)
	// Read existing site files with the retired withdrawal section. It is
	// omitted when the active configuration is saved. The version was
	// checked by the migration.
	onDisk := struct {
		Version          int `yaml:"version"`
		*Config          `yaml:",inline"`
		LegacyWithdrawal yaml.Node `yaml:"withdrawal"`
	}{Config: &file.cfg}
	// loadSiteFile has refused a second document.
	if err := dec.Decode(&onDisk); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}
	if err := file.cfg.Validate(); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}
	file.keys = keys
	return nil
}

// Validate reports the first setting that is missing or invalid.
func (cfg Config) Validate() error {
	if !article.ValidPathIdentity(cfg.PathIdentity) {
		return errors.New("invalid site path-identity")
	}
	if cfg.MailComplaintsTo != "" {
		if _, err := mail.ParseAddress(cfg.MailComplaintsTo); err != nil ||
			strings.IndexFunc(cfg.MailComplaintsTo, func(r rune) bool { return r < ' ' || r > '~' }) >= 0 {
			return errors.New("mail-complaints-to must be a valid mailbox")
		}
	}
	if cfg.Articles.MaxBytes <= 0 || cfg.Articles.HistoryWindow <= 0 {
		return errors.New("articles.max-bytes and articles.history-window must be positive")
	}
	if cfg.Login.Deadline < 0 || cfg.Web.LoginWait < 0 {
		return errors.New("login.deadline and web.login-wait must be positive")
	}
	if cfg.Web.MaxConnectionsPerAddress < 0 {
		return errors.New("web.max-connections-per-address must be positive")
	}
	if cfg.Reader.MaxSessionsPerAccount < 0 {
		return errors.New("reader.max-sessions-per-account must be positive")
	}
	if err := checkProxies("web.trusted-proxies", cfg.Web.TrustedProxies); err != nil {
		return err
	}
	if cfg.Articles.OwnerWithdrawalWindow <= 0 {
		return errors.New("articles.owner-withdrawal-window must be positive")
	}
	if cfg.Articles.CrosspostLimit <= 0 {
		return errors.New("articles.crosspost-limit must be positive")
	}
	if err := cfg.Spam.Validate(); err != nil {
		return err
	}
	if cfg.Reader.PostsPerHour < 0 || cfg.Reader.ModeratedPostsPerHour < 0 {
		return errors.New("reader.posts-per-hour and reader.moderated-posts-per-hour must be positive, or 0 for no limit")
	}
	if _, err := sitefile.ParseExpiryTime(cfg.Articles.ExpireAt); err != nil {
		return err
	}
	if err := cfg.Mail.validate(); err != nil {
		return err
	}
	if err := cfg.validateRuntime(); err != nil {
		return err
	}
	fields := []struct{ name, value string }{
		{"tls.certificate", cfg.TLS.Certificate},
		{"tls.key", cfg.TLS.Key},
		{"paths.storage", cfg.Paths.Storage},
		{"paths.peers", cfg.Paths.Peers},
		{"paths.nnrp", cfg.Paths.NNRP},
		{"paths.control-socket", cfg.Paths.Control},
	}
	for _, field := range fields {
		if field.value == "" {
			return fmt.Errorf("%s is required", field.name)
		}
	}
	if cfg.NNTP.Enabled && cfg.NNTP.Implicit == "" && cfg.NNTP.StartTLS == "" {
		return errors.New("nntp needs an implicit-tls or starttls address")
	}
	if cfg.Web.Enabled && cfg.Web.Address == "" {
		return errors.New("web.address is required when web is enabled")
	}
	if cfg.Metrics.Enabled && cfg.Metrics.Address == "" {
		return errors.New("metrics.address is required when metrics is enabled")
	}
	addresses := []struct{ name, value string }{
		{"nntp.implicit-tls", cfg.NNTP.Implicit},
		{"nntp.starttls", cfg.NNTP.StartTLS},
		{"web.address", cfg.Web.Address},
		{"metrics.address", cfg.Metrics.Address},
	}
	for _, address := range addresses {
		if address.value == "" {
			continue
		}
		_, port, err := net.SplitHostPort(address.value)
		if err != nil {
			return fmt.Errorf("%s: %w", address.name, err)
		}
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return fmt.Errorf("%s must use a numeric TCP port: %w", address.name, err)
		}
	}
	return nil
}

// LoadCertificate loads the configured certificate and key, and refuses a
// key that group or others may read, and a certificate outside its
// validity period or with an unparsable chain.
func (cfg Config) LoadCertificate(site string) (tls.Certificate, error) {
	keyFile := sitefile.Path(site, cfg.TLS.Key)
	cert, err := tls.LoadX509KeyPair(sitefile.Path(site, cfg.TLS.Certificate), keyFile)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("load site TLS certificate: %w", err)
	}
	if err := sitefile.CheckPrivate(keyFile); err != nil {
		return tls.Certificate{}, err
	}
	leaf := cert.Leaf
	if leaf == nil {
		leaf, err = x509.ParseCertificate(cert.Certificate[0])
		if err != nil {
			return tls.Certificate{}, fmt.Errorf("parse site TLS certificate: %w", err)
		}
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return tls.Certificate{}, errors.New("site TLS certificate is outside its validity period")
	}
	for _, der := range cert.Certificate[1:] {
		if _, err := x509.ParseCertificate(der); err != nil {
			return tls.Certificate{}, fmt.Errorf("parse site TLS certificate chain: %w", err)
		}
	}
	cert.Leaf = leaf
	return cert, nil
}

// CheckTokenFile refuses a metrics token file that group or others may
// read. A missing file is not refused: the endpoint then answers 503 until
// the file appears.
func (cfg Config) CheckTokenFile(site string) error {
	if cfg.Metrics.TokenFile == "" {
		return nil
	}
	err := sitefile.CheckPrivate(sitefile.Path(site, cfg.Metrics.TokenFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return secretFileError("metrics.token-file", err)
}

// Token reads the token of the metrics from its file. An error names neither the file
// nor what is in it.
func (m MetricsSettings) Token(site string) (string, error) {
	// The file can change between reloads, so its mode is checked each time.
	path := sitefile.Path(site, m.TokenFile)
	if err := sitefile.CheckPrivate(path); err != nil {
		return "", secretFileError("metrics.token-file", err)
	}
	raw, err := os.ReadFile(path)
	token := strings.TrimSpace(string(raw))
	if err == nil && token == "" {
		err = errors.New("it is empty")
	}
	if err != nil {
		return "", secretFileError("metrics.token-file", err)
	}
	return token, nil
}

// GenerateCertificate writes a self-signed certificate for localhost, valid
// for a year, and its key to the files named in files.
func GenerateCertificate(site string, files TLSSettings) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	now := time.Now()
	cert := &x509.Certificate{
		Subject:     pkix.Name{CommonName: "localhost"},
		NotBefore:   now.Add(-time.Minute),
		NotAfter:    now.AddDate(1, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.WriteFile(sitefile.Path(site, files.Key), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		return err
	}
	return os.WriteFile(sitefile.Path(site, files.Certificate), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644)
}
