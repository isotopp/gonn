// Package webserver makes gonn's HTTP servers, whose times cut off clients
// that are slow on purpose or gone, and not those on a slow line.
//
// A client has Timeout to send its request, and Timeout for a reply to
// begin. From then on it must take each chunk of a reply in Timeout, so a
// large attachment may take minutes on a phone, and a client that stops
// reading is cut off. This holds for one reply of an HTTP/2 connection as
// for the whole connection.
package webserver

import (
	"net/http"
	"time"
)

const (
	// Timeout is how long gonn waits for a client to send its request, and
	// to take a chunk of the reply.
	Timeout = 15 * time.Second
	// chunk is how many bytes of a reply a client must take in Timeout,
	// about 1 KiB a second. It is a TLS record, and a frame of HTTP/2.
	chunk = 16 << 10
)

// New returns a server for handler, without addresses or certificates.
func New(handler http.Handler) *http.Server {
	return &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler.ServeHTTP(&writer{w}, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       Timeout,
		WriteTimeout:      Timeout,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// On HTTP/2 the write timeout ends one reply, and to say so needs
		// the connection. When the client takes nothing from that, only
		// this ends it.
		HTTP2: &http.HTTP2Config{WriteByteTimeout: Timeout},
	}
}

// AllowWork gives the handler of a request, whose body has been read, time
// before the reply begins. Without it HTTP/2 ends the request after Timeout,
// and HTTP/1.1 its context.
func AllowWork(w http.ResponseWriter, limit time.Duration) error {
	return moveDeadlines(w, limit)
}

// writer is a reply whose deadline moves on while the client takes it.
type writer struct{ http.ResponseWriter }

// Unwrap is for http.ResponseController.
func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *writer) Write(data []byte) (int, error) {
	written := 0
	for {
		_ = moveDeadlines(w.ResponseWriter, Timeout)
		n, err := w.ResponseWriter.Write(data[written:min(written+chunk, len(data))])
		written += n
		if err != nil || written == len(data) {
			return written, err
		}
	}
}

// moveDeadlines sets both deadlines. On HTTP/1.1 the one for reading would
// otherwise pass during the reply, and end the request's context.
func moveDeadlines(w http.ResponseWriter, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(deadline); err != nil {
		return err
	}
	return controller.SetWriteDeadline(deadline)
}
