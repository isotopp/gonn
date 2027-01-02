package webserver_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/webserver"
)

// window is how much a client of these tests takes before it has read
// something.
const window = 64 << 10

// large does not fit into the buffers between the server and a client.
var large = bytes.Repeat([]byte("0123456789abcdef"), 20<<10)

// line is the connection of a client that may stop reading from the network.
type line struct {
	net.Conn
	mu   sync.Mutex
	dead bool
	gone chan struct{}
}

func (l *line) cut() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dead = true
}

func (l *line) Read(data []byte) (int, error) {
	l.mu.Lock()
	dead := l.dead
	l.mu.Unlock()
	if dead {
		<-l.gone
		return 0, net.ErrClosed
	}
	return l.Conn.Read(data)
}

func (l *line) Close() error {
	l.mu.Lock()
	select {
	case <-l.gone:
	default:
		close(l.gone)
	}
	l.mu.Unlock()
	return l.Conn.Close()
}

// overBoth runs a test over HTTP/1.1 and HTTP/2, in the fake network and
// time of a synctest bubble, with the times of the real server. The client's
// lines are sent to lines.
func overBoth(t *testing.T, handler http.HandlerFunc, run func(t *testing.T, client *http.Client, lines <-chan *line)) {
	t.Helper()
	t.Parallel()
	for _, name := range []string{"HTTP/1.1", "HTTP/2"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				server := httptest.NewTestServer(t, nil)
				server.EnableHTTP2 = name == "HTTP/2"
				server.Config = webserver.New(handler)
				server.Config.ErrorLog = log.New(io.Discard, "", 0)
				client := server.Client()
				defer server.Close()
				transport := client.Transport.(*http.Transport)
				transport.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerStream: window}
				lines := make(chan *line, 1)
				dial := transport.DialTLSContext
				transport.DialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
					conn, err := dial(ctx, network, address)
					if err != nil {
						return nil, err
					}
					raw := conn.(*tls.Conn).NetConn()
					// What the network itself holds, as a socket does.
					raw.(interface{ SetReadBufferSize(int) }).SetReadBufferSize(window)
					l := &line{Conn: raw, gone: make(chan struct{})}
					lines <- l
					return tls.Client(l, transport.TLSClientConfig), nil
				}
				run(t, client, lines)
			})
		})
	}
}

func get(t *testing.T, client *http.Client) *http.Response {
	t.Helper()
	response, err := client.Get("https://news.example/")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

// A reply on a slow line may take longer than the server's timeout, as long
// as the client goes on reading.
func TestASlowClientGetsItsWholeReply(t *testing.T) {
	overBoth(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(large) },
		func(t *testing.T, client *http.Client, _ <-chan *line) {
			began := time.Now()
			response := get(t, client)
			var got []byte
			part := make([]byte, 16<<10)
			for {
				time.Sleep(5 * time.Second)
				n, err := io.ReadFull(response.Body, part)
				got = append(got, part[:n]...)
				if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					break
				}
				if err != nil {
					t.Fatalf("after %s and %d bytes: %v", time.Since(began), len(got), err)
				}
			}
			if !bytes.Equal(got, large) || time.Since(began) < 4*webserver.Timeout {
				t.Errorf("%d bytes in %s", len(got), time.Since(began))
			}
		})
}

// A client that stops reading is cut off after the timeout, whether it only
// takes no more of one reply, or nothing at all from the network.
func TestAStalledClientIsCutOff(t *testing.T) {
	for name, dead := range map[string]bool{"one reply": false, "the network": true} {
		t.Run(name, func(t *testing.T) {
			took := make(chan time.Duration, 4)
			overBoth(t, func(w http.ResponseWriter, _ *http.Request) {
				// The client stops after the header.
				_ = http.NewResponseController(w).Flush()
				time.Sleep(time.Second)
				began := time.Now()
				for range 20 { // More than any window.
					if _, err := w.Write(large); err != nil {
						break
					}
				}
				took <- time.Since(began)
			}, func(t *testing.T, client *http.Client, lines <-chan *line) {
				if dead {
					// The network fills up before the client's window.
					client.Transport.(*http.Transport).HTTP2 = nil
				}
				_ = get(t, client)
				l := <-lines
				if dead {
					l.cut()
				}
				time.Sleep(3 * webserver.Timeout)
				select {
				case d := <-took:
					if d > 2*webserver.Timeout {
						t.Errorf("cut off after %s", d)
					}
				default:
					t.Errorf("the reply is still being written after %s", 3*webserver.Timeout)
				}
				_ = l.Close()
			})
		})
	}
}

// A handler that sets its own deadlines finds the connection behind the
// writer, and the time to send begins with the reply.
func TestTheTimeToSendBeginsWithTheReply(t *testing.T) {
	overBoth(t, func(w http.ResponseWriter, _ *http.Request) {
		if err := webserver.AllowWork(w, time.Minute); err != nil {
			t.Error(err)
		}
		time.Sleep(50 * time.Second)
		_, _ = w.Write(large)
	}, func(t *testing.T, client *http.Client, _ <-chan *line) {
		if got, err := io.ReadAll(get(t, client).Body); err != nil || len(got) != len(large) {
			t.Errorf("%d bytes, %v", len(got), err)
		}
	})
}

// A client gets a fixed time to send its request.
func TestASlowUploadIsCutOff(t *testing.T) {
	overBoth(t, func(w http.ResponseWriter, r *http.Request) {
		began := time.Now()
		_, err := io.ReadAll(r.Body)
		if err == nil || time.Since(began) > webserver.Timeout {
			t.Errorf("reading the request ended with %v after %s", err, time.Since(began))
		}
	}, func(t *testing.T, client *http.Client, _ <-chan *line) {
		body, upload := io.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer upload.Close()
			for range 60 {
				time.Sleep(time.Second)
				if _, err := upload.Write([]byte("x")); err != nil {
					return
				}
			}
		}()
		if response, err := client.Post("https://news.example/", "", body); err == nil {
			_ = response.Body.Close()
		}
		_ = body.Close()
		<-done
	})
}
