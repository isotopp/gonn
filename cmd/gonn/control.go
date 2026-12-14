package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/management"
	"gonn/internal/peers"
	"gonn/internal/sitefile"
)

const (
	controlAddressFile = ".control-address"
	controlTimeout     = 5 * time.Second
	// controlRequestSize bounds one request. It holds a group apply batch
	// of a few hundred thousand lines; the socket admits only the daemon's
	// user, so the bound limits memory, not trust.
	controlRequestSize = 8 << 20
)

type controlRequest struct {
	Action string   `json:"action"`
	Args   []string `json:"args,omitempty"`
}

// controlResponse is the daemon's reply. A command with structured output
// (runStructuredCommand) gets its reply in Data, as JSON, and no Output; the
// others get text in Output. A daemon from before Data existed sends only
// Output, which the client reports as an older daemon.
type controlResponse struct {
	Output string          `json:"output,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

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
		conn, err := net.DialTimeout("unix", path, controlTimeout)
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

	for {
		conn, err := s.socket.AcceptUnix()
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

func (s *daemon) serveConn(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(controlTimeout))
	dec := json.NewDecoder(io.LimitReader(conn, controlRequestSize))
	dec.DisallowUnknownFields()
	var req controlRequest
	if err := dec.Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(controlResponse{Error: err.Error()})
		return
	}
	if longStorageAction(req.Action) {
		// Allocation and retained-record scans can outlast the control deadline.
		_ = conn.SetDeadline(time.Time{})
	}
	_ = json.NewEncoder(conn).Encode(s.respond(ctx, req))
}

// respond runs req and puts its result in a reply: the data of a
// structured action, or the text of any other.
func (s *daemon) respond(ctx context.Context, req controlRequest) controlResponse {
	var resp controlResponse
	data, structured, err := s.handleStructured(ctx, req)
	if structured {
		if err == nil {
			resp.Data, err = json.Marshal(data)
		}
	} else {
		resp.Output, err = s.handle(ctx, req)
	}
	if err != nil {
		resp.Error = err.Error()
	}
	return resp
}

// handleStructured runs the control actions whose reply is data rather
// than text, for the commands that support --output json. structured is
// false for every other action.
func (s *daemon) handleStructured(ctx context.Context, req controlRequest) (data any, structured bool, err error) {
	switch req.Action {
	case "stats":
		return s.stats(ctx), true, nil
	case "peer.list":
		s.mu.Lock()
		defer s.mu.Unlock()
		return management.ListPeers(s.peers), true, nil
	case "peer.status":
		status, err := s.peerStatus(ctx, req.Args)
		return status, true, err
	case "storage.buffer.list":
		list, err := s.listBuffers(ctx, req.Args)
		return list, true, err
	case "user.list":
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.readers.List(), true, nil
	case "group.list":
		return s.admission.ListGroups(), true, nil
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

// longStorageAction reports whether a control action may outlast the
// control deadline: storage allocation, retained-record scans, and expiry.
func longStorageAction(action string) bool {
	switch action {
	case "storage.sync", "storage.buffer.list", "storage.buffer.drain", "storage.buffer.remove",
		"storage.buffer.autoremove", "storage.buffer.cleanup", "operator.expire":
		return true
	default:
		return false
	}
}

// changesReaderPostPolicy identifies control operations that can change the
// account, catalogue, or site settings a post was authorized under. They
// are also all the operations that change the NNTP sessions' settings
// other than the peer registry, which publishPeerRegistry publishes; handle
// publishes the session settings after each of them.
func changesReaderPostPolicy(action string) bool {
	switch action {
	case "reload", "config.set", "group.add", "group.moderate", "group.remove", "group.apply",
		"controlmsg.approve", "user.add", "user.rotate", "user.groups",
		"user.enable", "user.disable", "user.remove":
		return true
	default:
		return false
	}
}

// handle runs a control action. Actions on state a subsystem owns run
// without the daemon's mutex; handleLocked runs the rest under it.
func (s *daemon) handle(ctx context.Context, req controlRequest) (string, error) {
	if changesReaderPostPolicy(req.Action) {
		release := s.access.HoldPosts()
		defer release()
		// Runs before the post lock is released, so posts see the change
		// whole.
		defer s.publishSessionSettings()
	}
	switch req.Action {
	case "operator.expire":
		if len(req.Args) != 0 {
			return "", errors.New("expire takes no arguments")
		}
		result, err := s.admission.Expire(ctx, time.Now())
		if err != nil {
			return "", fmt.Errorf("expiry incomplete (%s): %w", strings.TrimSpace(result.String()), err)
		}
		return result.String(), nil
	case "storage.sync":
		return s.syncStorage(ctx)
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
	case "storage.rule.list":
		return s.storage.ListRules()
	case "storage.rule.set":
		return s.storage.SetRule(req.Args)
	case "storage.rule.remove":
		return s.storage.RemoveRule(req.Args)
	case "group.add":
		return s.admission.SetGroup(req.Args, true)
	case "group.moderate":
		return s.admission.SetGroup(req.Args, false)
	case "group.remove":
		return s.admission.RemoveGroup(req.Args)
	case "group.apply":
		return s.admission.ApplyGroups(req.Args)
	case "controlmsg.list":
		return s.admission.ListControls(ctx, req.Args)
	case "controlmsg.approve":
		return s.admission.ReviewControl(ctx, req.Args, true)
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
	case "peer.purge":
		return s.purgePeer(ctx, req.Args)
	case "peer.remove":
		return s.removePeer(ctx, req.Args)
	default:
		return s.handleLocked(req)
	}
}

// handleLocked runs the control actions that read or change the active
// configuration, the peer registry or the reader accounts, under the
// daemon's mutex.
func (s *daemon) handleLocked(req controlRequest) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch req.Action {
	case "reload":
		return s.reload()
	case "config.show":
		return s.showConfig()
	case "config.sources":
		return s.showSources(), nil
	case "config.set":
		return s.setConfig(req.Args)
	case "user.add", "user.rotate", "user.groups", "user.enable", "user.disable", "user.remove":
		next, err := s.readers.Change(s.site, req.Action, req.Args)
		if err != nil {
			return "", err
		}
		s.readers = next
		return "", nil
	case "peer.pause":
		return s.pausePeer(req.Args, true)
	case "peer.resume":
		return s.pausePeer(req.Args, false)
	case "peer.inbound.set":
		return s.savePeer(management.InboundPeer(s.peers, req.Args))
	case "peer.outbound.set":
		return s.savePeer(management.OutboundPeer(s.peers, req.Args))
	case "peer.inbound.remove":
		return s.savePeer(management.PeerWithoutDirection(s.peers, req.Args, true))
	case "peer.outbound.remove":
		return s.savePeer(management.PeerWithoutDirection(s.peers, req.Args, false))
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
// registry with it.
func (s *daemon) savePeer(peer peers.Peer, err error) (string, error) {
	if err != nil {
		return "", err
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
func callControl(ctx context.Context, site string, req controlRequest) (string, error) {
	resp, err := exchangeControl(ctx, site, req)
	return resp.Output, err
}

// exchangeControl sends req to the running site and returns its reply, or
// the error the site answered with.
func exchangeControl(ctx context.Context, site string, req controlRequest) (controlResponse, error) {
	address, err := os.ReadFile(sitefile.Path(site, controlAddressFile))
	if err != nil {
		return controlResponse{}, unreachable(fmt.Errorf("find the running site in %s: %w", describeSite(ctx, site), err))
	}
	dialer := net.Dialer{Timeout: controlTimeout}
	conn, err := dialer.DialContext(ctx, "unix", strings.TrimSuffix(string(address), "\n"))
	if err != nil {
		return controlResponse{}, unreachable(fmt.Errorf("connect to the running site in %s: %w", describeSite(ctx, site), err))
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if !longStorageAction(req.Action) {
		_ = conn.SetDeadline(time.Now().Add(controlTimeout))
	}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return controlResponse{}, err
	}
	var resp controlResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return controlResponse{}, err
	}
	if resp.Error != "" {
		return controlResponse{}, errors.New(resp.Error)
	}
	return resp, nil
}

func runControlCommand(cmd *cobra.Command, site string, req controlRequest) error {
	output, err := callControl(cmd.Context(), site, req)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), output)
	return err
}
