package keysource

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/pgpcontrol"
)

const (
	// maxBytes bounds a published file. That of the ISC has 125 KiB.
	maxBytes = 4 << 20
	// timeLimit is how long the download from one source may take.
	timeLimit = 30 * time.Second
	// maxRedirects bounds the redirects within a host.
	maxRedirects = 3
)

// Fetcher fetches the published files. The zero Fetcher is the one to use: its
// fields are for tests, with a server of their own. Nothing that a user or
// a message can set may reach them.
type Fetcher struct {
	// Addresses has another address for some of the sources.
	Addresses map[string]string
	// Roots replaces the certificate authorities of the system.
	Roots *x509.CertPool
	// Timeout replaces timeLimit.
	Timeout time.Duration
}

// Answer is what one source gave: keys or an error.
type Answer struct {
	// Address is that of the source, as in Key.Address.
	Address string
	// Keys are all keys there that gonn can read, also those of hierarchies
	// that it does not know. None of them is checked: use Key.Find.
	Keys []pgpcontrol.Key
	// Refused has the reason for each block that gonn cannot read. That is no
	// error, as long as the source has others.
	Refused []error
	// Err says why the source gave nothing.
	Err error
}

// Fetch asks the sources at the addresses, all at the same time, and answers in
// their order. Without an address, it asks each source of Keys. An address that
// is none of these is refused.
func (f Fetcher) Fetch(ctx context.Context, addresses ...string) []Answer {
	known := sources()
	if len(addresses) == 0 {
		addresses = known
	}
	answers := make([]Answer, len(addresses))
	var running sync.WaitGroup
	for i, address := range addresses {
		if !slices.Contains(known, address) {
			answers[i] = Answer{Address: address, Err: fmt.Errorf("%s: gonn fetches no keys from there", address)}
			continue
		}
		running.Go(func() { answers[i] = f.ask(ctx, address) })
	}
	running.Wait()
	return answers
}

// sources lists the addresses of the keys, each once.
func sources() []string {
	var list []string
	for _, key := range keys {
		if !slices.Contains(list, key.Address) {
			list = append(list, key.Address)
		}
	}
	return list
}

func (f Fetcher) ask(ctx context.Context, address string) Answer {
	answer := Answer{Address: address}
	data, err := f.get(ctx, address)
	if err == nil {
		answer.Keys, answer.Refused = pgpcontrol.ParseKeyBlocks(data)
		if len(answer.Keys) == 0 {
			err = errors.New("the answer has no key that gonn can read")
			if len(answer.Refused) > 0 {
				err = fmt.Errorf("%w: %w", err, answer.Refused[0])
			}
		}
	}
	if err != nil {
		answer.Err = fmt.Errorf("%s: %w", address, err)
	}
	return answer
}

func (f Fetcher) get(ctx context.Context, address string) ([]byte, error) {
	limit := f.Timeout
	if limit == 0 {
		limit = timeLimit
	}
	ctx, cancel := context.WithTimeoutCause(ctx, limit, fmt.Errorf("no complete answer within %s", limit))
	defer cancel()
	data, err := f.download(ctx, address)
	if err != nil && ctx.Err() != nil {
		// The error of the client only says that a context ended.
		return nil, context.Cause(ctx)
	}
	// The caller names the address, so the client need not.
	if failed, ok := errors.AsType[*url.Error](err); ok {
		err = failed.Err
	}
	return data, err
}

func (f Fetcher) download(ctx context.Context, address string) ([]byte, error) {
	if other, ok := f.Addresses[address]; ok {
		address = other
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if request.URL.Scheme != "https" {
		return nil, errors.New("gonn fetches keys over HTTPS only")
	}
	// Neither the version nor the site: they are nobody's business.
	request.Header.Set("User-Agent", "gonn")
	response, err := f.client().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered with status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("the answer is larger than %d MiB", maxBytes>>20)
	}
	return data, nil
}

// client returns a client for one request. It checks certificates, and honors
// the proxy in the environment, which sees only the name of the host.
func (f Fetcher) client() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                  http.ProxyFromEnvironment,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: f.Roots},
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
			// A small answer must not unpack to a large one.
			DisableCompression: true,
		},
		CheckRedirect: func(next *http.Request, before []*http.Request) error {
			if next.URL.Scheme != "https" || next.URL.Host != before[0].URL.Host {
				return errors.New("the server redirects to another host, or away from HTTPS")
			}
			if len(before) > maxRedirects {
				return errors.New("the server redirects too often")
			}
			return nil
		},
	}
}
