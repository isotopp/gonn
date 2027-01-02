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

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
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
	ctx = control.WithUser(ctx, control.UserOf(conn, req.User))
	_ = json.NewEncoder(conn).Encode(s.respond(ctx, control.ByCommand, req))
}

// respond runs req for by, and enters it in the journal if it can change
// something, or is a check. by is control.ByCommand or the name of an account, and comes from
// whoever calls respond, never from the request. Who ran the command is in ctx, and is only
// for the entry (control.User). The caller holds none of the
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
	ctx, named := control.CollectThings(control.CollectChange(ctx, req))
	var resp control.Response
	err := refuseToWeb(by, req)
	if err == nil {
		ended := s.endedSessions(ctx, by, req)
		if resp, err = s.run(ctx, by, req); err == nil && ended != nil {
			ended()
		}
	}
	if req.Action == "user.remove" && len(req.Args) > 0 {
		s.forgetRemovedReader(req.Args[0]) // Also if only the database is left.
	}
	if action.Effect != control.Reads {
		s.enterResult(ctx, by, req, resp.Output, err, *named...)
	}
	return resp, err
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

// expiryIncomplete is the error of an expiry that did only a part. What it did is no
// secret from the web, whatever the cause.
func expiryIncomplete(result admission.ExpiryResult, cause error) error {
	return refuseFor(fmt.Sprintf("expiry incomplete (%s)", result), cause)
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
