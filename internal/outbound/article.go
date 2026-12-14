package outbound

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"gonn/internal/article"
	"gonn/internal/spool"
)

// readStoredArticle resolves the current body from its Message-ID. It returns
// nil if the metadata or spool record is already unavailable.
func (s *Service) readStoredArticle(ctx context.Context, id string) ([]byte, error) {
	token, err := s.history.Token(ctx, id)
	if errors.Is(err, spool.ErrUnavailable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.storage.ReadArticle(token)
}

// outboundArticleBytes changes only the Path and Xref header fields. Working
// on encoded lines preserves the spelling and folding of all other headers.
func outboundArticleBytes(raw []byte, pathIdentity string) ([]byte, error) {
	crlf := []byte("\r\n")
	end := bytes.Index(raw, []byte("\r\n\r\n"))
	if end < 0 {
		return nil, errors.New("retained article has no header separator")
	}
	headers := raw[:end]
	result := make([]byte, 0, len(raw)+len(pathIdentity)+1)
	pathWritten, skip := false, false
	for len(headers) > 0 {
		line, rest, _ := bytes.Cut(headers, crlf)
		headers = rest
		if len(line) == 0 {
			return nil, errors.New("unexpected empty article header")
		}
		kind, offset := article.EncodedHeader(line)
		if kind != article.HeaderContinuation {
			// An article filed before gonn refused the obsolete blank before
			// the colon may still carry "Xref :" or "Path :", which other
			// servers can read as fields that relay would have to rewrite.
			if offset == 0 || bytes.ContainsAny(line[:offset-1], " \t") {
				return nil, errors.New("retained article contains a malformed header")
			}
			skip = kind == article.HeaderXref
			if kind == article.HeaderPath {
				if pathWritten {
					return nil, errors.New("retained article has duplicate Path headers")
				}
				at := offset
				for at < len(line) && (line[at] == ' ' || line[at] == '\t') {
					at++
				}
				identity, tail, _ := strings.Cut(string(line[at:]), "!")
				// The local injector has already added our Path identity.
				diagnostic, _, _ := strings.Cut(tail, "!")
				posted := diagnostic == ".POSTED" || strings.HasPrefix(diagnostic, ".POSTED.")
				if !strings.EqualFold(identity, pathIdentity) || !posted {
					result = append(result, line[:at]...)
					if at == offset {
						result = append(result, ' ')
					}
					result = append(result, pathIdentity...)
					result = append(result, '!')
					line = line[at:]
				}
				pathWritten = true
			}
		}
		if !skip {
			result = append(result, line...)
			result = append(result, crlf...)
		}
	}
	if !pathWritten {
		return nil, errors.New("retained article has no Path header")
	}
	return append(result, raw[end+2:]...), nil
}
