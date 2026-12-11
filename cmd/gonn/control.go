package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/admission"
	"gonn/internal/management"
	"gonn/internal/metadata"
	"gonn/internal/nntp"
	"gonn/internal/outbound"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/site"
	"gonn/internal/sitefile"
	"gonn/internal/storage"
)

const (
	controlAddressFile = ".control-address"
	metadataFilename   = "metadata.sqlite"
	controlTimeout     = 5 * time.Second
	controlRequestSize = 64 << 10
)

type controlRequest struct {
	Action string   `json:"action"`
	Args   []string `json:"args,omitempty"`
}

type controlResponse struct {
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

type controlServer struct {
	runtime     site.Runtime
	started     time.Time
	socket      *net.UnixListener
	site        string
	cfg         site.Config
	peers       peers.Registry
	history     *metadata.Store
	storage     *storage.Manager
	admission   *admission.Service
	transit     *nntp.Service
	reader      *nntp.Service
	readers     nntp.ReaderAccounts
	access      *nntp.Access
	outbound    *outbound.Service
	management  *management.Service
	certificate atomic.Pointer[tls.Certificate]
	mu          sync.Mutex

	flow          *peerflow.Flow
	expiryChanged chan struct{}
}

func serveSiteWithCertificateChecks(ctx context.Context, siteDir string, out io.Writer, certificateChecks <-chan time.Time) error {
	siteLock, err := lockControlFile(sitefile.Path(siteDir, ".serve.lock"))
	if err != nil {
		return err
	}
	defer siteLock.Close()
	settings, err := site.RuntimeFromEnv(os.LookupEnv)
	if err != nil {
		return err
	}
	settings = settings.Apply()
	slog.Info("runtime settings", "threads", settings.Threads, "ingest-workers", settings.IngestWorkers, "max-sessions", settings.MaxSessions,
		"metadata-readers", settings.MetadataReaders, "write-batch", settings.WriteBatch, "outbound-window", settings.OutboundWindow,
		"sync-interval", settings.Spool.SyncInterval, "sync-bytes", settings.Spool.SyncBytes,
		"spool-reserve", settings.Spool.Reserve, "storage-metrics-interval", settings.StorageMetricsPeriod())
	cfg, err := site.Read(siteDir)
	if err != nil {
		return err
	}
	certificate, err := cfg.LoadCertificate(siteDir)
	if err != nil {
		return err
	}
	catalogue, groupControls, err := admission.ReadGroups(siteDir)
	if err != nil {
		return err
	}
	registry, err := readPeerRegistry(sitefile.Path(siteDir, cfg.Paths.Peers))
	if err != nil {
		return err
	}
	readers, err := nntp.ReadReaderAccounts(siteDir)
	if err != nil {
		return err
	}
	history, err := openMetadata(ctx, siteDir, cfg, settings.MetadataOptions())
	if err != nil {
		return err
	}
	defer history.Close()
	storageManager, err := storage.Open(siteDir, sitefile.Path(siteDir, cfg.Paths.Storage), settings.Spool, history)
	if err != nil {
		return err
	}
	defer storageManager.Close()
	socketPath, err := filepath.Abs(sitefile.Path(siteDir, cfg.Paths.Control))
	if err != nil {
		return err
	}
	socketDir := filepath.Dir(socketPath)
	if cfg.Paths.Control == site.DefaultControlPath {
		if err := os.Mkdir(socketDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	if err := checkSocketDir(socketDir); err != nil {
		return err
	}
	socketLock, err := lockControlFile(socketPath + ".lock")
	if err != nil {
		return err
	}
	defer socketLock.Close()

	socket, err := listenControl(socketPath)
	if err != nil {
		return err
	}
	defer socket.Close()
	addressFile := sitefile.Path(siteDir, controlAddressFile)
	if err := sitefile.ReplaceFile(addressFile, []byte(socketPath+"\n")); err != nil {
		return err
	}
	defer os.Remove(addressFile)

	server := &controlServer{socket: socket, site: siteDir, cfg: cfg, peers: registry, flow: peerflow.New(registry), readers: readers, history: history, storage: storageManager, runtime: settings, started: time.Now()}
	server.outbound = outbound.New(outbound.Options{
		Site: siteDir, QueueRoot: sitefile.Path(siteDir, cfg.Paths.Peers), QueueOptions: settings.QueueOptions(),
		StreamWindow: settings.StreamWindow(), Flow: server.flow, History: history, Storage: storageManager,
		Settings: server.outboundSettings(),
	})
	defer server.outbound.Close()
	server.admission = admission.New(admission.Options{
		Site: siteDir, History: history, Storage: storageManager, Delivery: server.outbound,
		Articles: cfg.Articles, Groups: catalogue, Controls: groupControls,
	})
	server.certificate.Store(&certificate)
	server.access = nntp.NewAccess(server.sessionSettings())
	server.transit = server.newNNTPService(ctx, nntp.TransitRole)
	defer server.transit.Close()
	transit, err := server.transit.Prepare(cfg.Transit)
	if err != nil {
		return err
	}
	defer transit.Discard()
	server.reader = server.newNNTPService(ctx, nntp.ReaderRole)
	defer server.reader.Close()
	reader, err := server.reader.Prepare(cfg.Reader)
	if err != nil {
		return err
	}
	defer reader.Discard()
	server.management = management.New(management.Options{
		Site: siteDir, Certificate: server.currentCertificate, Locked: server.managementLocked, Started: server.started,
		Admission: server.admission, History: history, Storage: storageManager, Outbound: server.outbound,
	})
	https, err := server.management.PrepareHTTPS(cfg.Management)
	if err != nil {
		return err
	}
	metricsListener, err := server.management.PrepareMetrics(cfg.Metrics)
	if err != nil {
		https.Discard()
		return fmt.Errorf("bind metrics listener: %w", err)
	}
	transit.Commit()
	reader.Commit()
	https.Commit()
	metricsListener.Commit()
	defer server.management.Close()
	stopOutbound := server.outbound.Start(ctx)
	defer stopOutbound()
	stopCertificateChecks := server.watchCertificate(ctx, certificateChecks)
	defer stopCertificateChecks()
	server.expiryChanged = make(chan struct{}, 1)
	stopExpiry := server.watchExpiry(ctx)
	defer stopExpiry()
	stopWrapSweep := server.storage.WatchWrapped(ctx)
	defer stopWrapSweep()
	stopStorageCounts := server.storage.WatchReferences(ctx, settings.StorageMetricsPeriod())
	defer stopStorageCounts()
	fmt.Fprintln(out, "gonn ready")
	return server.serve(ctx)
}

// openMetadata opens the site's metadata store, which holds article
// history, the storage references, and the metabuf state. The daemon owns
// it and passes it to the subsystems that use it.
func openMetadata(ctx context.Context, siteDir string, cfg site.Config, options metadata.Options) (*metadata.Store, error) {
	return metadata.OpenWithOptions(ctx, filepath.Join(sitefile.Path(siteDir, cfg.Paths.Storage), metadataFilename), options)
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

func (s *controlServer) serve(ctx context.Context) error {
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

func (s *controlServer) serveConn(ctx context.Context, conn *net.UnixConn) {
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
	output, err := s.handle(ctx, req)
	resp := controlResponse{Output: output}
	if err != nil {
		resp.Error = err.Error()
	}
	_ = json.NewEncoder(conn).Encode(resp)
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
// other than the peer registry, which publishPeerRegistry publishes.
func changesReaderPostPolicy(action string) bool {
	switch action {
	case "reload", "config.set", "group.add", "group.moderate", "group.remove",
		"controlmsg.approve", "user.add", "user.rotate", "user.groups",
		"user.enable", "user.disable", "user.remove":
		return true
	default:
		return false
	}
}

func (s *controlServer) handle(ctx context.Context, req controlRequest) (string, error) {
	policyChange := changesReaderPostPolicy(req.Action)
	if policyChange {
		release := s.access.HoldPosts()
		defer release()
	}
	if req.Action == "storage.sync" {
		return s.syncStorage(ctx)
	}
	if req.Action == "peer.purge" {
		return s.purgePeer(ctx, req.Args)
	}
	if req.Action == "peer.status" {
		return s.peerStatus(ctx, req.Args)
	}
	if req.Action == "stats" {
		// Counting queues reads SQLite, so it runs without the server lock.
		s.mu.Lock()
		addresses := fmt.Sprintf("gonn is running\ntransit implicit TLS: %s\ntransit STARTTLS: %s\nreader implicit TLS: %s\nreader STARTTLS: %s\nmanagement HTTPS: %s\nmetrics HTTP: %s\n",
			s.transit.Address(nntp.ImplicitTLS), s.transit.Address(nntp.StartTLS),
			s.reader.Address(nntp.ImplicitTLS), s.reader.Address(nntp.StartTLS), s.management.Address(), s.management.MetricsAddress())
		s.mu.Unlock()
		return addresses + s.management.CountersText(ctx) + s.storage.StatsText(ctx), nil
	}
	if req.Action == "operator.expire" {
		if len(req.Args) != 0 {
			return "", errors.New("expire takes no arguments")
		}
		result, err := s.admission.Expire(ctx, time.Now())
		if err != nil {
			return "", fmt.Errorf("expiry incomplete (%s): %w", strings.TrimSpace(result.String()), err)
		}
		return result.String(), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if policyChange {
		// Runs before the mutex and the post lock are released, so the
		// sessions see the change as one step, and posts see it whole.
		defer s.publishSessionSettings()
	}
	switch req.Action {
	case "reload":
		cfg, err := site.Read(s.site)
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
		readers, err := nntp.LoadReaderAccounts(s.site, s.readers)
		if err != nil {
			return "", err
		}
		// The prepared reload holds the storage lock until it is
		// committed or discarded, as the daemon's mutex held storage
		// before.
		storageReload, err := s.storage.PrepareReload()
		if err != nil {
			return "", err
		}
		defer storageReload.Discard()
		peerRoot := sitefile.Path(s.site, cfg.Paths.Peers)
		registry, err := loadPeerRegistry(peerRoot, true)
		if err != nil {
			return "", err
		}
		if err := s.applySiteConfig(cfg, func() error {
			return management.PublishReloadedSubscriptions(peerRoot, registry)
		}); err != nil {
			return "", err
		}
		s.readers = readers
		groupsReload.Commit()
		s.publishPeerRegistry(registry)
		storageReload.Commit()
		return "reloaded site configuration\n", nil
	case "user.list":
		return s.readers.List(), nil
	case "user.add", "user.rotate", "user.groups", "user.enable", "user.disable", "user.remove":
		next, err := s.readers.Change(s.site, req.Action, req.Args)
		if err != nil {
			return "", err
		}
		s.readers = next
		return "", nil
	case "config.show":
		return s.showConfig()
	case "config.set":
		return s.setConfig(req.Args)
	case "storage.buffer.add":
		return s.storage.AddBuffer(req.Args)
	case "storage.buffer.list":
		return s.storage.ListBuffers(ctx, req.Args, s.cfg.Articles.HistoryWindow)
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
	case "group.list":
		return s.listGroups(), nil
	case "group.add":
		return s.setGroup(req.Args, true)
	case "group.moderate":
		return s.setGroup(req.Args, false)
	case "group.remove":
		return s.removeGroup(req.Args)
	case "controlmsg.list":
		return s.admission.ListControls(), nil
	case "controlmsg.approve":
		return s.admission.ReviewControl(req.Args, true)
	case "controlmsg.ignore":
		return s.admission.ReviewControl(req.Args, false)
	case "peer.list":
		return s.listPeers(), nil
	case "peer.pause":
		return s.pausePeer(req.Args, true)
	case "peer.resume":
		return s.pausePeer(req.Args, false)
	case "peer.inbound.set":
		return s.setInboundPeer(req.Args)
	case "peer.outbound.set":
		return s.setOutboundPeer(req.Args)
	case "peer.inbound.remove":
		return s.removePeerDirection(req.Args, true)
	case "peer.outbound.remove":
		return s.removePeerDirection(req.Args, false)
	case "peer.user.add":
		return s.setPeerUser(req.Args, true)
	case "peer.user.rotate":
		return s.setPeerUser(req.Args, false)
	case "peer.user.remove":
		return s.removePeerUser(req.Args)
	case "peer.user.list":
		return s.listPeerUsers(req.Args)
	case "peer.subscription.show":
		return s.showSubscription(req.Args)
	case "peer.subscription.limit":
		return s.updateSubscription(req.Args, true)
	case "peer.subscription.request":
		return s.updateSubscription(req.Args, false)
	default:
		return "", fmt.Errorf("unknown control action %q", req.Action)
	}
}

// applySiteConfig prepares new listeners before calling publish. The daemon
// holds mu until publication and listener activation complete.
func (s *controlServer) applySiteConfig(cfg site.Config, publish func() error) error {
	if cfg.Paths != s.cfg.Paths {
		return errors.New("changes to site data paths require a daemon restart")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	certificate, err := cfg.LoadCertificate(s.site)
	if err != nil {
		return err
	}
	transit, err := s.transit.Prepare(cfg.Transit)
	if err != nil {
		return err
	}
	defer transit.Discard()
	reader, err := s.reader.Prepare(cfg.Reader)
	if err != nil {
		return err
	}
	defer reader.Discard()
	https, err := s.management.PrepareHTTPS(cfg.Management)
	if err != nil {
		return err
	}
	defer https.Discard()
	metricsListener, err := s.management.PrepareMetrics(cfg.Metrics)
	if err != nil {
		return fmt.Errorf("bind metrics listener: %w", err)
	}
	defer metricsListener.Discard()
	if err := publish(); err != nil {
		return err
	}
	s.certificate.Store(&certificate)
	expiryChanged := s.cfg.Articles.ExpireAt != cfg.Articles.ExpireAt
	s.cfg = cfg
	s.admission.PublishArticles(cfg.Articles)
	s.publishOutboundSettings()
	if expiryChanged {
		select {
		case s.expiryChanged <- struct{}{}:
		default:
		}
	}
	transit.Commit()
	reader.Commit()
	https.Commit()
	metricsListener.Commit()
	return nil
}

func (s *controlServer) newNNTPService(ctx context.Context, role nntp.Role) *nntp.Service {
	return nntp.New(ctx, nntp.Options{
		Role: role, Certificate: s.currentCertificate, Access: s.access, Admission: s.admission,
		Flow: s.flow, History: s.history, Storage: s.storage,
		SessionLimit: s.runtime.SessionLimit(), IngestLimit: s.runtime.IngestLimit(),
	})
}

// sessionSettings requires controlServer.mu.
func (s *controlServer) sessionSettings() nntp.Settings {
	return nntp.Settings{
		Registry: s.peers, Readers: s.readers, ReaderEnabled: s.cfg.Reader.Enabled, Catalogue: s.admission.Groups(),
		PathIdentity: s.cfg.PathIdentity, ComplaintsTo: s.cfg.MailComplaintsTo,
	}
}

// publishSessionSettings requires controlServer.mu. It hands the NNTP
// sessions the registry, reader accounts, catalogue and configuration they
// check.
func (s *controlServer) publishSessionSettings() {
	s.access.Publish(s.sessionSettings())
}

// managementLocked calls fn under controlServer.mu with the state the
// management handlers read and change.
func (s *controlServer) managementLocked(fn func(management.Daemon)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(management.Daemon{
		Registry: s.peers, ManagementEnabled: s.cfg.Management.Enabled, MetricsTokenFile: s.cfg.Metrics.TokenFile,
		PeerRoot: sitefile.Path(s.site, s.cfg.Paths.Peers), PublishRegistry: s.publishPeerRegistry,
	})
}

func (s *controlServer) currentCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	certificate := s.certificate.Load()
	if certificate == nil {
		return nil, errors.New("no active TLS certificate")
	}
	return certificate, nil
}

func callControl(ctx context.Context, site string, req controlRequest) (string, error) {
	address, err := os.ReadFile(sitefile.Path(site, controlAddressFile))
	if err != nil {
		return "", fmt.Errorf("find the running site: %w", err)
	}
	dialer := net.Dialer{Timeout: controlTimeout}
	conn, err := dialer.DialContext(ctx, "unix", strings.TrimSuffix(string(address), "\n"))
	if err != nil {
		return "", fmt.Errorf("connect to the running site: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if !longStorageAction(req.Action) {
		_ = conn.SetDeadline(time.Now().Add(controlTimeout))
	}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return "", err
	}
	var resp controlResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return "", err
	}
	if resp.Error != "" {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

func controlCommands(site *string) []*cobra.Command {
	stats := &cobra.Command{
		Use:   "stats",
		Short: "Show the running site's status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "stats"})
		},
	}
	reload := &cobra.Command{
		Use:   "reload",
		Short: "Load valid settings from the site's configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "reload"})
		},
	}
	return []*cobra.Command{stats, reload, operatorCommand(site), peerCommand(site), storageCommand(site), readerUserCommand(site)}
}

func runControlCommand(cmd *cobra.Command, site string, req controlRequest) error {
	output, err := callControl(cmd.Context(), site, req)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), output)
	return err
}
