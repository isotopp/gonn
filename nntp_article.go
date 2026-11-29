package main

import (
	"bufio"
	"bytes"
	"errors"
	"log/slog"
	"strings"

	"gonn/internal/article"
)

var (
	errArticleTooLarge = errors.New("article exceeds the size limit")
	errArticleFraming  = errors.New("invalid article framing")
)

func (s *nntpSession) ihave(args string) error {
	id := strings.Trim(args, " \t")
	if !article.ValidMessageID(id) {
		return s.reply(501, "Expected a Message-ID")
	}
	disposition, release := s.service.admission.offer(s.service.ctx, id, true)
	switch disposition {
	case transferRefused:
		return s.reply(435, "Article not wanted")
	case transferDeferred:
		return s.reply(436, "Article transfer deferred")
	}

	disposition, err := s.receiveIHAVE(id, release)
	switch disposition {
	case transferAccepted:
		return s.reply(235, "Article transferred")
	case transferRejected:
		return s.reply(437, "Article rejected: "+err.Error())
	case transferDeferred:
		slog.Warn("article transfer deferred", "message-id", id, "error", err)
		return s.reply(436, "Article transfer deferred")
	default:
		return err
	}
}

func (s *nntpSession) checkArticle(args string) error {
	id := strings.Trim(args, " \t")
	if !article.ValidMessageID(id) {
		return s.reply(501, "Expected a Message-ID")
	}
	disposition, _ := s.service.admission.offer(s.service.ctx, id, false)
	switch disposition {
	case transferRefused:
		return s.reply(438, id)
	case transferDeferred:
		return s.reply(431, id)
	default:
		return s.reply(238, id)
	}
}

func (s *nntpSession) takeArticle(args string) (bool, error) {
	id := strings.Trim(args, " \t")
	if !article.ValidMessageID(id) {
		if err := s.discardArticle(); err != nil {
			return true, err
		}
		return false, s.reply(501, "Expected a Message-ID")
	}

	disposition, release := s.service.admission.offer(s.service.ctx, id, true)
	var err error
	if disposition == transferWanted {
		disposition, err = s.receiveArticle(id)
		release()
	} else if err := s.discardArticle(); err != nil {
		return true, err
	}

	switch disposition {
	case transferAccepted:
		return false, s.reply(239, id)
	case transferRefused, transferRejected:
		return false, s.reply(439, id)
	case transferDeferred:
		if err != nil {
			slog.Warn("streaming article transfer deferred", "message-id", id, "error", err)
		}
		return true, s.reply(400, "Article transfer temporarily unavailable")
	default:
		return true, err
	}
}

func (s *nntpSession) discardArticle() error {
	_, err := readNNTPArticle(s.reader, 0)
	if errors.Is(err, errArticleTooLarge) || errors.Is(err, errArticleFraming) {
		return nil // The terminator was consumed despite rejection.
	}
	return err
}

func (s *nntpSession) receiveIHAVE(id string, release func()) (transferDisposition, error) {
	defer release()
	if err := s.reply(335, "Send article"); err != nil {
		return transferWanted, err
	}
	return s.receiveArticle(id)
}

func (s *nntpSession) receiveArticle(id string) (transferDisposition, error) {
	admission := s.service.admission
	raw, err := readNNTPArticle(s.reader, admission.state().settings.MaxBytes)
	if errors.Is(err, errArticleTooLarge) || errors.Is(err, errArticleFraming) {
		return transferRejected, err
	}
	if err != nil {
		return transferWanted, err
	}
	return admission.file(s.service.ctx, s.identity.Peer, id, raw)
}

// readNNTPArticle consumes a whole NNTP data block, including rejected blocks,
// and returns only the original article bytes. An I/O error before the final
// dot leaves the session out of sync and must close the connection.
func readNNTPArticle(reader *bufio.Reader, maxBytes int) ([]byte, error) {
	var article []byte
	var rejection error
	continued, previousCR := false, false
	for {
		part, err := reader.ReadSlice('\n')
		complete := err == nil
		if !complete && !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
		if !continued && complete && bytes.Equal(part, []byte(".\r\n")) {
			return article, rejection
		}

		if rejection == nil {
			if !validArticleFragment(part, complete, previousCR) {
				rejection = errArticleFraming
			}
			if !continued && part[0] == '.' {
				if len(part) < 2 || part[1] != '.' {
					rejection = errArticleFraming
				}
				part = part[1:]
			}
			if len(part) > maxBytes-len(article) {
				rejection = errArticleTooLarge
			}
			if rejection == nil {
				article = append(article, part...)
			} else {
				article = nil
			}
		}
		continued = !complete
		previousCR = !complete && part[len(part)-1] == '\r'
	}
}

// A large line may break at the buffer boundary, including between CR and LF.
func validArticleFragment(part []byte, complete, previousCR bool) bool {
	if previousCR {
		return complete && len(part) == 1
	}
	if complete {
		if !bytes.HasSuffix(part, []byte("\r\n")) {
			return false
		}
		part = part[:len(part)-2]
	} else if part[len(part)-1] == '\r' {
		part = part[:len(part)-1]
	}
	return !bytes.ContainsAny(part, "\x00\r")
}
