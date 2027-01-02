package article

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"

	"github.com/isotopp/gonn/internal/logtext"
)

// ErrNoEntity is returned by Entity for a multipart/mixed body that holds
// no entity of the media type.
var ErrNoEntity = errors.New("the multipart/mixed body holds no such entity")

// Entity finds the entity of mediaType in an article or body part with
// headers and body: the whole body when its Content-Type is mediaType, or
// the first part of that type of a multipart/mixed body, as RFC 5537
// §5.2.1 places an application/news-groupinfo and §5.2.3 an
// application/news-checkgroups. Its content transfer encoding is undone.
// found is false, with a nil error, for a body of another type or without
// a Content-Type. A multipart/mixed body without the entity is
// ErrNoEntity. Malformed Content-Type parameters matter only for a
// multipart type, which needs its boundary. A malformed MIME structure or an unknown transfer encoding
// is another error.
func Entity(headers textproto.MIMEHeader, body []byte, mediaType string) (content []byte, found bool, err error) {
	value := headers.Get("Content-Type")
	if value == "" {
		return nil, false, nil
	}
	kind, params, err := mime.ParseMediaType(value)
	if err != nil {
		kind, _, _ = strings.Cut(value, ";")
		kind = strings.ToLower(strings.TrimSpace(kind))
		if strings.HasPrefix(kind, "multipart/") {
			return nil, false, fmt.Errorf("Content-Type %q: %w", logtext.Value(value), err)
		}
	}
	switch {
	case kind == mediaType:
		content, err := decodeTransfer(headers.Get("Content-Transfer-Encoding"), body)
		return content, err == nil, err
	case kind != "multipart/mixed":
		return nil, false, nil
	}
	boundary := params["boundary"]
	if boundary == "" {
		return nil, false, errors.New("multipart/mixed without a boundary")
	}
	parts := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := parts.NextRawPart()
		if errors.Is(err, io.EOF) {
			return nil, false, ErrNoEntity
		}
		if err != nil {
			return nil, false, fmt.Errorf("multipart/mixed body: %w", logtext.Error(err))
		}
		partKind, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil || partKind != mediaType {
			continue
		}
		raw, err := io.ReadAll(part)
		if err != nil {
			return nil, false, fmt.Errorf("multipart/mixed body: %w", logtext.Error(err))
		}
		content, err := decodeTransfer(part.Header.Get("Content-Transfer-Encoding"), raw)
		return content, err == nil, err
	}
}

// decodeTransfer undoes a content transfer encoding (RFC 2045 §6).
func decodeTransfer(encoding string, body []byte) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "7bit", "8bit", "binary":
		return body, nil
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(bytes.NewReader(body)))
	case "base64":
		decoded, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding,
			strings.NewReader(strings.Join(strings.Fields(string(body)), ""))))
		if err != nil {
			return nil, fmt.Errorf("base64 body: %w", err)
		}
		return decoded, nil
	default:
		return nil, fmt.Errorf("unknown Content-Transfer-Encoding %q", logtext.Value(encoding))
	}
}
