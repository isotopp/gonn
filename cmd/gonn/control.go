package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/admission"
	"gonn/internal/control"
	"gonn/internal/management"
	"gonn/internal/peers"
	"gonn/internal/reader"
)

func checkSocketDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || int(stat.Uid) != os.Geteuid() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("control socket directory %s must be private and owned by the daemon user", dir)
	}
	return nil
}

func lockControlFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return file, nil
}

func listenControl(path string) (*net.UnixListener, error) {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("refusing to replace non-socket file %s", path)
		}
		conn, err := net.DialTimeout("unix", path, control.Timeout)
		if err == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("control socket %s is already in use", path)
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	socket, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = socket.Close()
		return nil, err
	}
	return socket, nil
}

func (s *daemon) serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { _ = s.socket.Close() })
	var active sync.WaitGroup
	defer func() {
		cancel()
		active.Wait()
		stop()
	}()

	accept := newPatientAccept(s.socket.AcceptUnix, func(err error) {
		slog.Warn("control socket cannot take a connection", "error", err)
	})
	for {
		conn, err := accept.next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		active.Go(func() {
			s.serveConn(ctx, conn)
		})
	}
}

const (
	// acceptPause is how long the control socket waits after it could not take a
	// connection.
	acceptPause = 100 * time.Millisecond
	// acceptLogInterval is how often that is logged at most.
	acceptLogInterval = time.Minute
)

// patientAccept takes connections, and tries again when one cannot be taken. Mostly
// that is for want of a file, and files get free again.
type patientAccept struct {
	accept func() (*net.UnixConn, error)
	warn   func(error)
	warned time.Time
}

func newPatientAccept(accept func() (*net.UnixConn, error), warn func(error)) *patientAccept {
	return &patientAccept{accept: accept, warn: warn}
}

// next returns an error only when ctx has ended or the socket is closed.
func (p *patientAccept) next(ctx context.Context) (*net.UnixConn, error) {
	for {
		conn, err := p.accept()
		if err == nil || ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
			return conn, err
		}
		if p.warned.IsZero() || time.Since(p.warned) >= acceptLogInterval {
			p.warned = time.Now()
			p.warn(err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(acceptPause):
		}
	}
}

func (s *daemon) serveConn(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(control.Timeout))
	dec := json.NewDecoder(io.LimitReader(conn, control.RequestSize))
	dec.DisallowUnknownFields()
	var req control.Request
	if err := dec.Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(control.Response{Error: err.Error()})
		return
	}
	if control.LongAction(req.Action) {
		// Allocation, retained-record scans and a mail check can outlast the
		// control deadline.
		_ = conn.SetDeadline(time.Time{})
	}
	_ = json.NewEncoder(conn).Encode(s.respond(ctx, control.ByCommand, req))
}

// respond runs req for by, and enters it in the journal if it can change
// something, or is a check. by is control.ByCommand or the name of an account, and comes from
// whoever calls respond, never from the request. The caller holds none of the
// daemon's locks.
func (s *daemon) respond(ctx context.Context, by string, req control.Request) control.Response {
	resp, err := s.carryOut(ctx, by, req)
	if err != nil {
		resp.Error = err.Error()
	}
	return resp
}

// carryOut is respond for a caller that needs the error itself, and not only its
// text. The reply has none.
func (s *daemon) carryOut(ctx context.Context, by string, req control.Request) (control.Response, error) {
	action, found := control.ActionOf(req.Action)
	if !found {
		return control.Response{}, fmt.Errorf("unknown control action %q", req.Action)
	}
	ctx, named := control.CollectThings(ctx)
	var resp control.Response
	err := refuseToWeb(by, req)
	if err == nil {
		resp, err = s.run(ctx, by, req)
	}
	if action.Effect != control.Reads {
		s.enterResult(ctx, by, req, resp.Output, err, *named...)
	}
	return resp, err
}

// run runs req for by and puts its result in a reply: the data of a structured
// action, or the text of any other.
func (s *daemon) run(ctx context.Context, by string, req control.Request) (resp control.Response, err error) {
	data, structured, err := s.handleStructured(ctx, req)
	if !structured {
		resp.Output, err = s.handle(ctx, by, req)
	} else if err == nil {
		resp.Data, err = json.Marshal(data)
	}
	return resp, err
}

// handleStructured runs the control actions whose reply is data rather
// than text, for the commands that support --output json. structured is
// false for every other action.
func (s *daemon) handleStructured(ctx context.Context, req control.Request) (data any, structured bool, err error) {
	switch req.Action {
	case "stats":
		return s.stats(ctx), true, nil
	case "config.sources":
		return s.settings(), true, nil
	case "admin.log":
		log, err := s.readJournal(ctx, req.Args)
		return log, true, err
	case "peer.list":
		s.mu.Lock()
		defer s.mu.Unlock()
		return management.ListPeers(s.peers), true, nil
	case "peer.status":
		status, err := s.peerStatus(req.Args)
		return status, true, err
	case "storage.buffer.list":
		list, err := s.listBuffers(ctx, req.Args)
		return list, true, err
	case "storage.rule.list":
		list, err := s.storage.ListRules()
		return list, true, err
	case "storage.sync.plan":
		plan, err := s.planSync(req.Args)
		return plan, true, err
	case "admin.list":
		return s.admins.Accounts().List(), true, nil
	case "user.list":
		s.mu.Lock()
		defer s.mu.Unlock()
		list := s.readers.List()
		list.SiteLimits = &reader.SiteLimits{PostsPerHour: s.cfg.Reader.PostsPerHour, ModeratedPostsPerHour: s.cfg.Reader.ModeratedPostsPerHour}
		return list, true, nil
	case "controlkey.list":
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.controlKeys.ListAt(time.Now()), true, nil
	case "controlkey.look":
		offer, err := s.lookAtControlKey(req.Args)
		return offer, true, err
	case "controlkey.refresh":
		refresh, err := s.refreshControlKeys(ctx)
		return refresh, true, err
	case "group.list":
		list, err := s.admission.ListGroups(req.Args)
		return list, true, err
	case "group.find":
		page, err := s.admission.FindGroups(req.Args)
		return page, true, err
	case "group.show":
		details, err := s.showGroup(req.Args)
		return details, true, err
	case "group.try":
		trial, err := s.admission.TryPatterns(req.Args)
		return trial, true, err
	case "group.junk.plan":
		plan, err := s.planJunk(req.Args)
		return plan, true, err
	case "group.junk.list":
		list, err := s.listJunk(req.Args)
		return list, true, err
	case "group.unknown.list":
		list, err := s.listUnknown(ctx, req.Args)
		return list, true, err
	case "group.unknown.show", "group.unknown.like":
		if len(req.Args) != 1 {
			return nil, true, errors.New("expected one group")
		}
		if req.Action == "group.unknown.like" {
			list, err := s.admission.GroupsLike(ctx, req.Args[0])
			return list, true, err
		}
		answer, err := s.admission.LookUpUnknownGroup(ctx, req.Args[0])
		return answer, true, err
	case "controlmsg.list":
		list, err := s.admission.ListControls(ctx, req.Args)
		return list, true, err
	case "controlmsg.show":
		details, err := s.admission.ShowControl(ctx, req.Args)
		return details, true, err
	case "controlmsg.find":
		found, err := s.admission.FindControl(ctx, req.Args)
		return found, true, err
	case "moderators.show":
		list, err := s.showModerators(req.Args)
		return list, true, err
	case "motd.show":
		motd, err := s.showMotd(req.Args)
		return motd, true, err
	case "controlmsg.compare":
		comparison, err := s.admission.CompareCheckgroups(ctx, req.Args)
		return comparison, true, err
	case "spam.drop.plan":
		plan, err := s.planSpamDrop(req.Args)
		return plan, true, err
	case "spam.settings":
		settings, err := s.spamSettings(req.Args)
		return settings, true, err
	case "spam.limit":
		answer, err := s.trySpamLimit(req.Args)
		return answer, true, err
	case "spam.status":
		status, err := s.spamStatus(req.Args)
		return status, true, err
	case "spam.list":
		list, err := s.listSpamHits(ctx, req.Args)
		return list, true, err
	case "spam.show":
		shown, err := s.showSpam(ctx, req.Args)
		return shown, true, err
	case "spam.find":
		page, err := s.findSpamHits(ctx, req.Args)
		return page, true, err
	case "spam.view":
		viewed, err := s.viewSpamArticle(ctx, req.Args)
		return viewed, true, err
	case "spam.test":
		test, err := s.testSpam(ctx, req.Args)
		return test, true, err
	case "spam.rule.list":
		list, err := s.listSpamRules(req.Args)
		return list, true, err
	case "spam.rule.check":
		checked, err := s.checkSpamRule(ctx, req.Args)
		return checked, true, err
	case "spam.rule.try":
		try, err := s.trySpamRule(ctx, req.Args)
		return try, true, err
	case "search.status":
		return s.searchStatus(ctx), true, nil
	default:
		return nil, false, nil
	}
}

// listBuffers lists the buffers by metabuf, or, given one buffer name,
// the articles that buffer retains.
func (s *daemon) listBuffers(ctx context.Context, args []string) (textReply, error) {
	switch len(args) {
	case 0:
		return s.storage.ListBuffers(ctx)
	case 1:
		return s.storage.ListRetained(ctx, args[0], s.config().Articles.HistoryWindow)
	default:
		return nil, errors.New("expected at most one buffer name")
	}
}

// changesReaderPostPolicy identifies control operations that can change the
// account, catalogue, moderators list, or site settings a post was
// authorized under. They are also all the operations that change the NNTP
// sessions' settings other than the peer registry, which
// publishPeerRegistry publishes, and the message of the day, which
// motdAction publishes; handle publishes the session settings after each
// of them.
func changesReaderPostPolicy(action string) bool {
	switch action {
	case "reload", "config.set", "group.add", "group.moderate", "group.remove", "group.apply", "group.describe",
		"group.unknown.create", "group.unknown.create-like", "controlmsg.approve", "controlmsg.apply-checkgroups", "user.add", "user.rotate", "user.groups", "user.moderates",
		"user.limit", "user.enable", "user.disable", "user.remove",
		"moderators.set", "moderators.clear":
		return true
	default:
		return false
	}
}

// handle runs a control action for by, as respond has it. Actions on state a subsystem owns run
// without the daemon's mutex; handleLocked runs the rest under it.
func (s *daemon) handle(ctx context.Context, by string, req control.Request) (string, error) {
	if changesReaderPostPolicy(req.Action) {
		release, err := s.readerCore.HoldPosts(ctx, func() error {
			_, err := s.articles.State()
			return err
		})
		if err != nil {
			return "", &control.Refusal{Words: "nothing was changed, because a reader's post that is being filed cannot be finished", Cause: err}
		}
		defer release()
		// Runs before the post lock is released, so posts see the change
		// whole.
		defer s.publishSessionSettings()
	}
	switch req.Action {
	case "storage.sync", "storage.buffer.retire":
		defer s.warnJunkOff() // They can take its buffer away.
	}
	switch req.Action {
	case "operator.expire":
		if len(req.Args) != 0 {
			return "", errors.New("expire takes no arguments")
		}
		result, err := s.admission.Expire(ctx, time.Now())
		if err != nil {
			return "", expiryIncomplete(result, err)
		}
		return result.String() + "\n", nil
	case "storage.sync":
		return s.syncStorage(ctx, req.Args)
	case "storage.discard":
		shown, err := shownPlan(req.Args)
		if err != nil {
			return "", err
		}
		return s.storage.Discard(shown)
	case "storage.check":
		if len(req.Args) != 0 {
			return "", errors.New("check takes no arguments")
		}
		return s.checkStores(ctx)
	case "storage.buffer.add":
		return s.storage.AddBuffer(req.Args)
	case "storage.buffer.retire":
		return s.storage.RetireBuffer(ctx, req.Args)
	case "storage.buffer.drain":
		return s.storage.DrainBuffer(ctx, req.Args)
	case "storage.buffer.remove":
		return s.storage.RemoveBuffer(ctx, req.Args)
	case "storage.buffer.autoremove":
		return s.storage.AutoRemoveBuffer(ctx, req.Args)
	case "storage.buffer.cleanup":
		return s.storage.CleanupBuffers(ctx, req.Args)
	case "storage.metabuf.add":
		return s.storage.AddMetabuf(req.Args)
	case "storage.metabuf.remove":
		return s.storage.RemoveMetabuf(req.Args)
	case "storage.rule.set":
		return s.storage.SetRule(req.Args)
	case "storage.rule.remove":
		return s.storage.RemoveRule(req.Args)
	case "group.add":
		return s.admission.SetGroup(req.Args, true)
	case "group.moderate":
		return s.admission.SetGroup(req.Args, false)
	case "group.describe":
		return s.admission.DescribeGroup(req.Args)
	case "group.remove":
		return s.admission.RemoveGroup(req.Args)
	case "group.remove.plan":
		return s.admission.PlanRemoval(req.Args)
	case "group.apply":
		return s.admission.ApplyGroups(req.Args)
	case "group.unknown.create":
		return s.admission.CreateUnknownGroups(ctx, req.Args)
	case "group.unknown.create-like":
		return s.admission.CreateGroupsLike(ctx, req.Args)
	case "group.junk.enable":
		return s.enableJunk(ctx, by, req.Args)
	case "group.junk.disable":
		return s.disableJunk(ctx, by, req.Args)
	case "spam.drop":
		return s.spamDrop(ctx, by, req.Args)
	case "controlmsg.approve":
		return s.admission.ReviewControl(ctx, req.Args, true)
	case "controlmsg.apply-checkgroups":
		return s.admission.ApplyCheckgroups(ctx, req.Args)
	case "controlmsg.applied":
		return s.admission.RecordAppliedCheckgroups(ctx, req.Args)
	case "controlmsg.forget":
		return s.admission.ForgetAppliedCheckgroups(ctx, req.Args)
	case "controlmsg.ignore":
		return s.admission.ReviewControl(ctx, req.Args, false)
	case "controlmsg.checkgroups":
		// The script runs the binary of this daemon, by its absolute path,
		// so it does not depend on the operator's PATH.
		binary, err := os.Executable()
		if err != nil {
			binary = "gonn"
		}
		return s.admission.CheckgroupsScript(ctx, req.Args, binary)
	case "controlkey.import":
		return s.importControlKey(req.Args)
	case "mail.check":
		return s.checkMail(ctx, req.Args)
	case "search.rebuild":
		return s.rebuildHeaders()
	case "peer.purge":
		return s.purgePeer(req.Args)
	case "peer.remove":
		return s.removePeer(ctx, req.Args)
	default:
		return s.handleLocked(by, req)
	}
}

// expiryIncomplete is the error of an expiry that did only a part. What it did is no
// secret from the web, whatever the cause.
func expiryIncomplete(result admission.ExpiryResult, cause error) error {
	return refuseFor(fmt.Sprintf("expiry incomplete (%s)", result), cause)
}

// handleLocked runs the control actions that read or change the active
// configuration, the peer registry, or the reader or admin accounts, under
// the daemon's mutex.
func (s *daemon) handleLocked(by string, req control.Request) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch req.Action {
	case "reload":
		return s.reload()
	case "config.show":
		return s.showConfig()
	case "config.set":
		return s.setConfig(req.Args)
	case "moderators.address", "moderators.set", "moderators.clear":
		return s.moderatorsAction(req.Action, req.Args)
	case "controlkey.pattern", "controlkey.enable", "controlkey.disable", "controlkey.remove", "controlkey.defaults":
		return s.controlKeyAction(req.Action, req.Args)
	case "group.junk.add":
		return s.addJunk(req.Args)
	case "group.junk.remove":
		return s.removeJunk(req.Args)
	case "group.unknown.junk":
		return s.junkUnknown(req.Args)
	case "spam.rule.add":
		return s.changeSpamRule(req.Args, true)
	case "spam.rule.set":
		return s.changeSpamRule(req.Args, false)
	case "spam.rule.remove":
		return s.removeSpamRules(req.Args)
	case "motd.set", "motd.clear":
		return s.motdAction(req.Action, req.Args)
	case "user.add", "user.rotate", "user.groups", "user.moderates", "user.limit", "user.enable", "user.disable", "user.remove":
		return s.changeReaders(req.Action, req.Args)
	case "admin.add", "admin.rotate", "admin.access", "admin.enable", "admin.disable", "admin.remove":
		return s.changeAdmins(req.Action, req.Args)
	case "peer.pause":
		return s.pausePeer(req.Args, true)
	case "peer.resume":
		return s.pausePeer(req.Args, false)
	case "peer.spam":
		return s.savePeer(management.PeerWithSpam(s.peers, req.Args))
	case "peer.inbound.set":
		return s.savePeer(management.InboundPeer(s.peers, req.Args))
	case "peer.outbound.set":
		peer, err := management.OutboundPeer(s.peers, req.Args)
		if err == nil && by != control.ByCommand {
			err = management.CheckOutboundFromWeb(s.peers, peer, req.Args)
		}
		return s.savePeer(peer, err)
	case "peer.inbound.remove":
		return s.savePeer(management.PeerWithoutDirection(s.peers, req.Args, true))
	case "peer.outbound.remove":
		return s.savePeer(management.PeerWithoutDirection(s.peers, req.Args, false))
	case "peer.legacy.inbound.set":
		return s.savePeer(management.LegacyInboundPeer(s.peers, req.Args))
	case "peer.legacy.outbound.set":
		return s.savePeer(management.LegacyOutboundPeer(s.peers, req.Args))
	case "peer.legacy.inbound.remove":
		return s.savePeer(management.PeerWithoutLegacyDirection(s.peers, req.Args, true))
	case "peer.legacy.outbound.remove":
		return s.savePeer(management.PeerWithoutLegacyDirection(s.peers, req.Args, false))
	case "peer.user.add":
		return s.savePeer(management.PeerWithUser(s.peers, req.Args, true))
	case "peer.user.rotate":
		return s.savePeer(management.PeerWithUser(s.peers, req.Args, false))
	case "peer.user.remove":
		return s.savePeer(management.PeerWithoutUser(s.peers, req.Args))
	case "peer.user.list":
		return management.ListPeerUsers(s.peers, req.Args)
	case "peer.subscription.show":
		return management.ShowSubscription(s.peers, req.Args)
	case "peer.subscription.limit":
		return s.updateSubscription(req.Args, true)
	case "peer.subscription.request":
		return s.updateSubscription(req.Args, false)
	default:
		return "", fmt.Errorf("unknown control action %q", req.Action)
	}
}

// savePeer requires the daemon's mutex. It saves a peer one of the
// management peer changes returned, unless that failed, and publishes the
// registry with it. A new peer starts with an empty queue: one left under its
// name is deleted first, and if that fails, the peer is not made.
func (s *daemon) savePeer(peer peers.Peer, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if _, found := s.peers.Lookup(peer.Name); !found {
		// SavePeer checks both too, but a refused peer must not cost the queue.
		if _, err := s.peers.WithPeer(peer); err != nil {
			return "", err
		}
		if err := management.CheckPeerLoaded(s.peerRoot(), s.peers, peer.Name); err != nil {
			return "", err
		}
		if err := s.discardLeftQueue(peer.Name); err != nil {
			return "", err
		}
	}
	next, err := management.SavePeer(s.peerRoot(), s.peers, peer)
	if err != nil {
		return "", err
	}
	s.publishPeerRegistry(next)
	return peer.Name + "\n", nil
}

// callControl sends req to the running site and returns the text of the
// reply.
func callControl(ctx context.Context, site string, req control.Request) (string, error) {
	resp, err := exchangeControl(ctx, site, req)
	return resp.Output, err
}

// exchangeControl sends req to the running site and returns its reply, or
// the error the site answered with. A site that cannot be reached is named
// with where its directory came from, and exits 3.
func exchangeControl(ctx context.Context, site string, req control.Request) (control.Response, error) {
	resp, err := control.Exchange(ctx, site, req)
	if unreachableErr, ok := errors.AsType[*control.UnreachableError](err); ok {
		return resp, unreachable(fmt.Errorf("%s the running site in %s: %w", unreachableErr.Step, describeSite(ctx, site), unreachableErr.Err))
	}
	return resp, err
}

func runControlCommand(cmd *cobra.Command, site string, req control.Request) error {
	output, err := callControl(cmd.Context(), site, req)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), output)
	return err
}
