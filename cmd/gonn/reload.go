package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/junklist"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/submission"
)

// A configuration change runs in three steps, all under the daemon's
// mutex:
//
//   - prepare: each subsystem that reacts to the change prepares it without
//     making it visible. prepareSite validates the configuration, loads the
//     certificate and binds the new listeners; a reload also prepares the
//     group file (admission), the storage rules (storage), the reader
//     accounts and the peer registry. A prepared change is committed or
//     discarded, and a failing step discards everything prepared before it,
//     so a failed change leaves the running daemon as it was.
//   - write: the change is saved (site.yaml for config set, the effective
//     subscriptions for a reload). Failing here also discards everything.
//   - commit: nothing can fail any more. activate makes the configuration
//     active and hands admission its article settings; the listeners
//     switch; then the registry, outbound delivery (configuration and
//     registry in one Publish) and the NNTP sessions get theirs.

// listenerChange is a prepared listener change of one service.
type listenerChange interface {
	Commit()
	Discard()
}

// listeners are the prepared listeners of the NNTP and management
// services.
type listeners []listenerChange

// prepareListeners requires the daemon's mutex. It binds the listeners cfg
// names; on error, it discards those it already prepared.
func (s *daemon) prepareListeners(cfg site.Config) (_ listeners, err error) {
	defer func() { err = s.explainOwnPort(cfg, err) }()
	var prepared listeners
	nntpListeners, err := s.nntp.Prepare(cfg.NNTP)
	if err != nil {
		return nil, err
	}
	prepared = append(prepared, nntpListeners)
	https, err := s.management.PrepareHTTPS(cfg.Web)
	if err != nil {
		prepared.discard()
		return nil, err
	}
	prepared = append(prepared, https)
	metricsListener, err := s.management.PrepareMetrics(cfg.Metrics)
	if err != nil {
		prepared.discard()
		return nil, fmt.Errorf("bind metrics listener: %w", err)
	}
	return append(prepared, metricsListener), nil
}

func (l listeners) commit() {
	for _, change := range l {
		change.Commit()
	}
}

func (l listeners) discard() {
	for i := len(l) - 1; i >= 0; i-- {
		l[i].Discard()
	}
}

// siteChange is a site configuration prepared for activation: the
// configuration as site.yaml holds it and the effective one.
type siteChange struct {
	file site.Config
	keys site.Keys
	cfg  site.Config
	// kept names the restart-only settings whose running value cfg keeps
	// although file changes it.
	kept        []string
	certificate tls.Certificate
	mail        submission.Settings
	listeners   listeners
	done        bool
}

// prepareSite requires the daemon's mutex. file is the configuration as
// site.yaml holds it, and keys the keys the file holds. prepareSite puts
// the serve flags and variables over it, keeps the running value of each
// restart-only setting, checks that the effective configuration can
// replace the active one and that its secret files are private, loads its
// certificate and mail settings and binds its listeners. The caller commits
// the change with activate or discards it.
func (s *daemon) prepareSite(file site.Config, keys site.Keys) (*siteChange, error) {
	if file.Paths != s.cfg.Paths {
		return nil, errors.New("changes to site data paths require a daemon restart")
	}
	cfg, err := site.Effective(file, s.flags, s.env)
	if err != nil {
		return nil, err
	}
	cfg, kept, err := site.KeepRestartOnly(s.cfg, cfg)
	if err != nil {
		return nil, err
	}
	certificate, err := cfg.LoadCertificate(s.site)
	if err != nil {
		return nil, err
	}
	if err := cfg.CheckTokenFile(s.site); err != nil {
		return nil, err
	}
	mail, err := cfg.LoadMail(s.site)
	if err != nil {
		return nil, err
	}
	prepared, err := s.prepareListeners(cfg)
	if err != nil {
		return nil, err
	}
	return &siteChange{file: file, keys: keys, cfg: cfg, kept: kept, certificate: certificate, mail: mail, listeners: prepared}, nil
}

// Discard closes the listeners the change bound. It does nothing after
// activate.
func (c *siteChange) Discard() {
	if c.done {
		return
	}
	c.done = true
	c.listeners.discard()
}

// activate requires the daemon's mutex. It makes the prepared configuration
// active: the certificate, the configuration with the mail settings, and
// admission's article settings (which reschedule expiry when its time
// changed), those of the spam filter, then the listeners, warning about an
// exposed metrics listener and a short metrics token, reader mode, whose end ends the
// sessions in it, the header file, which is deleted or made beside other work, and the
// history of metrics.
// The caller then publishes the settings outbound delivery and the NNTP
// sessions read, with publishPeerRegistry or publishSettings.
func (s *daemon) activate(change *siteChange) {
	change.done = true
	s.certificate.Store(&change.certificate)
	s.file = change.file
	s.keys = change.keys
	s.cfg = change.cfg
	s.mail = change.mail
	s.admission.PublishArticles(change.cfg.Articles)
	s.spam.Publish(change.cfg.Spam)
	s.management.SetLoginWait(change.cfg.Web.LoginWait)
	change.listeners.commit()
	s.nntp.SetReaderMode(change.cfg.Reader.Enabled)
	s.headers.SetEnabled(change.cfg.Search.Enabled)
	s.metrics.SetEnabled(showsMetrics(change.cfg.Web))
	s.warnExposedMetrics()
	s.warnShortMetricsToken()
}

// warnExposedMetrics requires the daemon's mutex. It warns when the plain
// metrics listener, which has no authentication, is bound to an address
// other than loopback. The bound address is checked, so a host name counts
// as what it resolved to, and an unspecified address as exposed.
func (s *daemon) warnExposedMetrics() {
	bound := s.management.MetricsAddress()
	if bound == "" {
		return
	}
	if address, err := netip.ParseAddrPort(bound); err == nil && address.Addr().IsLoopback() {
		return
	}
	slog.Warn("plain metrics listener is not on loopback; it serves peer names and traffic without authentication", "address", bound)
}

// shortMetricsToken is the length in characters under which gonn warns. A token made as
// the handbook says has 64.
const shortMetricsToken = 32

// warnShortMetricsToken requires the daemon's mutex. It warns of a token that could be
// guessed, if the web listener is there to try it on. A site with one goes on working.
func (s *daemon) warnShortMetricsToken() {
	if !s.cfg.Web.Enabled || s.cfg.Metrics.TokenFile == "" {
		return
	}
	// A file that cannot be used is logged when somebody asks for the metrics.
	if token, err := s.cfg.Metrics.Token(s.site); err == nil && utf8.RuneCountInString(token) < shortMetricsToken {
		slog.Warn("metrics token has fewer than 32 characters; it could be guessed")
	}
}

const junkSetting = "articles.junk"

// warnJunkOff logs that the group junk is switched on without effect, and that a
// site carries a group of that name.
func (s *daemon) warnJunkOff() {
	state := s.admission.State()
	if err := state.JunkOff(); err != nil && state.Articles.Junk {
		slog.Warn("articles for unknown groups are rejected although "+junkSetting+" is true", "reason", err)
	} else if _, carried := state.Groups.Lookup(groups.Junk); carried {
		slog.Info("the site carries a group called junk, so it cannot have the group junk for unknown groups; remove it to use " + junkSetting)
	}
}

// setConfig changes one setting in the configuration as site.yaml holds
// it: prepare, write site.yaml keeping the operator's comments, commit. It
// refuses if site.yaml has changes that are not loaded.
// When a flag or variable gives the setting, the saved value waits behind
// it, and the output says so.
func (s *daemon) setConfig(args []string) (string, error) {
	if len(args) != 2 {
		return "", fmt.Errorf("config.set requires a setting and value")
	}
	file := s.file
	if err := file.Set(args[0], args[1]); err != nil {
		return "", err
	}
	if args[0] == junkSetting && file.Articles.Junk {
		state := s.admission.State()
		if err := admission.NoRoomFor(groups.Junk, state.Groups, state.Storage); err != nil {
			return "", fmt.Errorf("the group junk cannot be switched on: %w", err)
		}
	}
	if err := s.checkDropSetting(args[0], file.Spam); err != nil {
		return "", err
	}
	// The save writes every key file holds, so they are the file's keys
	// from then on.
	keys, err := site.KeysOf(file)
	if err != nil {
		return "", err
	}
	change, err := s.prepareSite(file, keys)
	if err != nil {
		return "", err
	}
	defer change.Discard()
	if err := s.checkConfigLoaded(); err != nil {
		return "", err
	}
	// A site.yaml of an older version, put there since the start, is
	// migrated before the save merges into it, so that the original is
	// kept and the comments of the removed keys move with them.
	if err := migrateSite(s.site); err != nil {
		return "", err
	}
	if err := sitefile.UpdateYAML(sitefile.Path(s.site, site.File), file); err != nil {
		return "", err
	}
	before := s.cfg.Controls
	s.activate(change)
	if s.cfg.Controls != before {
		s.renewControlChecks()
	}
	s.publishSettings()
	if override := site.Override(args[0], s.flags, s.env); override != "" {
		return "updated " + args[0] + " in site.yaml; " + override + " still sets the value in use\n", nil
	}
	return "updated " + args[0] + "\n", nil
}

// reload requires the daemon's mutex. It reads the site's configuration,
// group file, reader and admin accounts, message of the day, moderators list,
// control message keys, junk list, spam rules, storage rules and peers again, and activates
// them all or, on any error, none. A restart-only setting that site.yaml changes keeps its running
// value; the output and one log line name each. The output also warns if dropped
// articles leave no copies.
func (s *daemon) reload() (string, error) {
	cfg, keys, err := site.ReadKeys(s.site)
	if err != nil {
		return "", err
	}
	// The prepared groups reload holds the groups lock until it is
	// committed or discarded, so a control message accepted meanwhile
	// is not lost, as the daemon's mutex kept it out before.
	groupsReload, err := s.admission.PrepareGroupsReload()
	if err != nil {
		return "", err
	}
	defer groupsReload.Discard()
	// prepareSite refuses a changed paths.nnrp, so the running one is read.
	nnrpDir := s.nnrpDir()
	readers, err := reader.LoadAccounts(nnrpDir, s.readers)
	if err != nil {
		return "", err
	}
	adminAccounts, err := admins.Load(s.site)
	if err != nil {
		return "", err
	}
	motd, err := reader.LoadMotd(nnrpDir)
	if err != nil {
		return "", err
	}
	moderatorsList, err := moderators.Load(nnrpDir)
	if err != nil {
		return "", err
	}
	controlKeys, err := controlkeys.Load(s.site)
	if err != nil {
		return "", err
	}
	junkList, err := junklist.Load(s.site)
	if err != nil {
		return "", err
	}
	spamRules, err := spamrules.Load(s.site)
	if err != nil {
		return "", err
	}
	// The prepared reload holds the storage lock until it is committed or
	// discarded, as the daemon's mutex held storage before.
	storageReload, err := s.storage.PrepareReload()
	if err != nil {
		return "", err
	}
	defer storageReload.Discard()
	peerRoot := sitefile.Path(s.site, cfg.Paths.Peers)
	registry, err := management.LoadPeerRegistry(peerRoot, true)
	if err != nil {
		return "", err
	}
	change, err := s.prepareSite(cfg, keys)
	if err != nil {
		return "", err
	}
	defer change.Discard()
	if err := management.PublishReloadedSubscriptions(peerRoot, registry); err != nil {
		return "", err
	}
	s.activate(change)
	before := s.readers
	s.readers = readers
	s.admins.Publish(adminAccounts)
	s.motd = motd
	s.moderators = moderatorsList
	s.controlKeys = controlKeys
	// Storage first: a filing reads the groups and then the storage
	// (admission.State), so with the new groups it also gets the new rules.
	storageReload.Commit()
	groupsReload.Commit()
	s.spamRules.Use(spamRules)
	s.useJunkList(junkList) // After the groups lock is free, which it takes.
	s.renewControlChecks()  // It takes the groups lock too.
	s.publishPeerRegistry(registry)
	s.warnJunkOff()
	warning := s.warnNoSpamCopies()
	s.addresses.Refresh()
	s.removeDroppedUserDatabases(before)
	logSources(site.SiteSources(s.cfg, s.keys, s.flags, s.env), s.runtimeSources)
	if len(change.kept) == 0 {
		return "reloaded site configuration\n" + warning, nil
	}
	kept := strings.Join(change.kept, ", ")
	slog.Warn("reload kept restart-only settings until the next start", "settings", strings.Join(change.kept, ","))
	return "reloaded site configuration\nrestart-only settings kept at their running value until the next start: " + kept + "\n" + warning, nil
}

// publishPeerRegistry requires the daemon's mutex. It makes next the
// active registry: the peer flow fences the links of peers that next
// pauses or removes, and outbound delivery and the NNTP sessions read the
// registry, with the rest of their settings, from then on. The addresses of
// the legacy peers come first, so that who is attached after the flow has the
// registry can ask again and gets the new answer.
func (s *daemon) publishPeerRegistry(next peers.Registry) {
	s.peers = next
	s.addresses.Publish(next)
	s.flow.Publish(next)
	s.publishSettings()
}

// publishSettings requires the daemon's mutex. It hands outbound delivery
// and the NNTP sessions the active registry and the parts of the
// configuration they read.
func (s *daemon) publishSettings() {
	s.outbound.Publish(s.outboundSettings())
	s.access.Publish(s.sessionSettings())
	s.readerCore.Publish(s.readerSettings())
}

// outboundSettings requires the daemon's mutex.
func (s *daemon) outboundSettings() outbound.Settings {
	return outbound.Settings{Registry: s.peers, TransitEnabled: s.cfg.NNTP.Enabled}
}

// sessionSettings requires the daemon's mutex.
func (s *daemon) sessionSettings() nntp.Settings {
	return nntp.Settings{
		Registry: s.peers, PathIdentity: s.cfg.PathIdentity,
		LoginDeadline: s.cfg.Login.Deadline, SessionsPerReader: s.cfg.Reader.MaxSessionsPerAccount,
	}
}

// readerSettings requires the daemon's mutex. The catalogue comes from
// admission.
func (s *daemon) readerSettings() reader.Settings {
	return reader.Settings{
		Accounts: s.readers, Catalogue: s.admission.Groups(), Junk: s.cfg.Articles.Junk,
		PathIdentity: s.cfg.PathIdentity, ComplaintsTo: s.cfg.MailComplaintsTo,
		Motd: s.motd, Moderators: s.moderators, Mail: s.mail,
		PostLimits: postlimit.Limits{Posts: s.cfg.Reader.PostsPerHour, Moderated: s.cfg.Reader.ModeratedPostsPerHour},
	}
}

// publishSessionSettings hands the NNTP sessions and the reader core their
// settings after a change the daemon's mutex does not cover: the group
// catalogue, which admission owns.
func (s *daemon) publishSessionSettings() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access.Publish(s.sessionSettings())
	s.readerCore.Publish(s.readerSettings())
}

// checkConfigLoaded requires the daemon's mutex. It refuses to save over changes
// to site.yaml that are not loaded.
func (s *daemon) checkConfigLoaded() error {
	return sitefile.CheckLoaded(sitefile.Path(s.site, site.File), func() (bool, error) {
		saved, err := site.Read(s.site)
		if err != nil {
			return false, err
		}
		return sitefile.SameYAML(saved, s.file)
	})
}
