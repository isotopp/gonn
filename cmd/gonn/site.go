package main

import (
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
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gonn/internal/article"
	"gonn/internal/spool"

	"go.yaml.in/yaml/v3"
)

const (
	siteFile            = "site.yaml"
	defaultCycbuffName  = "default.cycbuff"
	defaultCycbuffBytes = 1 << 30
)

type siteConfig struct {
	PathIdentity     string          `yaml:"path-identity"`
	MailComplaintsTo string          `yaml:"mail-complaints-to,omitempty"`
	Transit          nntpSettings    `yaml:"transit"`
	Reader           nntpSettings    `yaml:"reader"`
	Management       listener        `yaml:"management"`
	Metrics          metricsSettings `yaml:"metrics"`
	Articles         articleSettings `yaml:"articles"`
	TLS              tlsSettings     `yaml:"tls"`
	Paths            dataPaths       `yaml:"paths"`
}

type nntpSettings struct {
	Enabled  bool   `yaml:"enabled"`
	Implicit string `yaml:"implicit-tls"`
	StartTLS string `yaml:"starttls"`
}

type articleSettings struct {
	MaxBytes              int           `yaml:"max-bytes"`
	HistoryWindow         time.Duration `yaml:"history-window"`
	ExpireAt              string        `yaml:"expire-at"`
	CrosspostLimit        int           `yaml:"crosspost-limit"`
	OwnerWithdrawalWindow time.Duration `yaml:"owner-withdrawal-window"`
}

func defaultArticleSettings() articleSettings {
	return articleSettings{
		MaxBytes: 128 << 10, HistoryWindow: 90 * 24 * time.Hour, ExpireAt: defaultExpiryTime,
		CrosspostLimit: 5, OwnerWithdrawalWindow: 30 * 24 * time.Hour,
	}
}

type listener struct {
	Enabled bool   `yaml:"enabled"`
	Address string `yaml:"address"`
}

// metricsSettings expose counters in the Prometheus text format. TokenFile
// enables GET /metrics on the management HTTPS listener for requests that
// present its token as a bearer token. Enabled starts a separate listener
// that serves the same metrics over plain HTTP without authentication.
type metricsSettings struct {
	TokenFile string `yaml:"token-file,omitempty"`
	Enabled   bool   `yaml:"enabled"`
	Address   string `yaml:"address"`
}

type tlsSettings struct {
	Certificate string `yaml:"certificate"`
	Key         string `yaml:"key"`
}

type dataPaths struct {
	Storage string `yaml:"storage"`
	Peers   string `yaml:"peers"`
	Control string `yaml:"control-socket"`
}

func defaultSite() siteConfig {
	return siteConfig{
		PathIdentity: "gonn",
		Transit:      nntpSettings{Enabled: true, Implicit: "127.0.0.1:1564", StartTLS: "127.0.0.1:1118"},
		Reader:       nntpSettings{Implicit: "127.0.0.1:1563", StartTLS: "127.0.0.1:1119"},
		Management:   listener{Address: "127.0.0.1:8443"},
		Metrics:      metricsSettings{Address: "127.0.0.1:9564"},
		Articles:     defaultArticleSettings(),
		TLS:          tlsSettings{Certificate: "tls/cert.pem", Key: "tls/key.pem"},
		Paths:        dataPaths{Storage: "storage", Peers: "peers", Control: defaultControlPath},
	}
}

func initSite(site, cert, key string) (err error) {
	if (cert == "") != (key == "") {
		return errors.New("--tls-cert and --tls-key must be provided together")
	}
	cfg := defaultSite()
	if cert != "" {
		if cfg.TLS.Certificate, err = filepath.Abs(cert); err != nil {
			return err
		}
		if cfg.TLS.Key, err = filepath.Abs(key); err != nil {
			return err
		}
		if _, err = cfg.loadCertificate(site); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(site, 0700); err != nil {
		return err
	}

	lock := sitePath(site, ".init.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("reserve site for initialization: %w", err)
	}
	defer os.Remove(lock)

	filename := sitePath(site, siteFile)
	if _, err := os.Lstat(filename); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("site already initialized at %s", filename)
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
		dir := sitePath(site, name)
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
		if err := generateCertificate(site, cfg.TLS); err != nil {
			return err
		}
	}
	if err := makeDir(cfg.Paths.Storage); err != nil {
		return err
	}
	if err := spool.Create(filepath.Join(sitePath(site, cfg.Paths.Storage), defaultCycbuffName), defaultCycbuffBytes); err != nil {
		return err
	}
	if err := makeDir(cfg.Paths.Peers); err != nil {
		return err
	}

	// Publish the configuration last so serve sees only a complete site.
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	draft := filepath.Join(lock, siteFile)
	if err := os.WriteFile(draft, data, 0600); err != nil {
		return err
	}
	defer os.Remove(draft)
	return os.Rename(draft, filename)
}

func readSite(site string) (siteConfig, error) {
	cfg := siteConfig{
		PathIdentity: "gonn", Articles: defaultArticleSettings(),
	}
	filename := sitePath(site, siteFile)
	f, err := os.Open(filename)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	// Read existing site files with the retired withdrawal section. It is
	// omitted when the active configuration is saved.
	onDisk := struct {
		*siteConfig      `yaml:",inline"`
		LegacyWithdrawal yaml.Node `yaml:"withdrawal"`
	}{siteConfig: &cfg}
	if err := dec.Decode(&onDisk); err != nil {
		return cfg, fmt.Errorf("%s: %w", filename, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected one YAML document")
		}
		return cfg, fmt.Errorf("%s: %w", filename, err)
	}
	if err := cfg.validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", filename, err)
	}
	return cfg, nil
}

func (cfg siteConfig) validate() error {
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
	if cfg.Articles.OwnerWithdrawalWindow <= 0 {
		return errors.New("articles.owner-withdrawal-window must be positive")
	}
	if cfg.Articles.CrosspostLimit <= 0 {
		return errors.New("articles.crosspost-limit must be positive")
	}
	if _, err := parseExpiryTime(cfg.Articles.ExpireAt); err != nil {
		return err
	}
	fields := []struct{ name, value string }{
		{"tls.certificate", cfg.TLS.Certificate},
		{"tls.key", cfg.TLS.Key},
		{"paths.storage", cfg.Paths.Storage},
		{"paths.peers", cfg.Paths.Peers},
		{"paths.control-socket", cfg.Paths.Control},
	}
	for _, field := range fields {
		if field.value == "" {
			return fmt.Errorf("%s is required", field.name)
		}
	}
	for _, service := range []struct {
		name string
		nntpSettings
	}{{"transit", cfg.Transit}, {"reader", cfg.Reader}} {
		if service.Enabled && service.Implicit == "" && service.StartTLS == "" {
			return fmt.Errorf("%s needs an implicit-tls or starttls address", service.name)
		}
	}
	if cfg.Management.Enabled && cfg.Management.Address == "" {
		return errors.New("management.address is required when management is enabled")
	}
	if cfg.Metrics.Enabled && cfg.Metrics.Address == "" {
		return errors.New("metrics.address is required when metrics is enabled")
	}
	addresses := []struct{ name, value string }{
		{"transit.implicit-tls", cfg.Transit.Implicit},
		{"transit.starttls", cfg.Transit.StartTLS},
		{"reader.implicit-tls", cfg.Reader.Implicit},
		{"reader.starttls", cfg.Reader.StartTLS},
		{"management.address", cfg.Management.Address},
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

func sitePath(site, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(site, name)
}

func (cfg siteConfig) loadCertificate(site string) (tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(sitePath(site, cfg.TLS.Certificate), sitePath(site, cfg.TLS.Key))
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("load site TLS certificate: %w", err)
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

func generateCertificate(site string, files tlsSettings) error {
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
	if err := os.WriteFile(sitePath(site, files.Key), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		return err
	}
	return os.WriteFile(sitePath(site, files.Certificate), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644)
}
