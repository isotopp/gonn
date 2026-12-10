package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	outboundStreamWindow      = 64
	maxCapabilityResponseSize = 64 << 10
)

// streaming negotiates after authentication. A legacy peer may probe
// STREAMING through MODE STREAM when CAPABILITIES is unavailable.
func (c *outboundClient) streaming() (bool, error) {
	if err := c.conn.SetDeadline(time.Now().Add(outboundLoginTimeout)); err != nil {
		return false, err
	}
	if err := c.command("CAPABILITIES"); err != nil {
		return false, err
	}
	code, _, err := c.response()
	if err != nil {
		return false, err
	}
	switch code {
	case 101:
		return c.readStreamingCapability()
	case 500, 501, 502:
		if err := c.command("MODE STREAM"); err != nil {
			return false, err
		}
		code, _, err := c.response()
		if err != nil {
			return false, err
		}
		switch code {
		case 203:
			return true, nil
		case 500, 501, 502:
			return false, nil
		default:
			return false, fmt.Errorf("unexpected downstream MODE STREAM response (status %d)", code)
		}
	default:
		return false, fmt.Errorf("unexpected downstream CAPABILITIES response (status %d)", code)
	}
}

func (c *outboundClient) readStreamingCapability() (bool, error) {
	found := false
	for remaining := maxCapabilityResponseSize; remaining > 0; {
		line, err := c.reader.ReadSlice('\n')
		if err != nil {
			return false, err
		}
		remaining -= len(line)
		if remaining < 0 || !bytes.HasSuffix(line, []byte("\r\n")) {
			return false, errors.New("invalid downstream capability list")
		}
		if bytes.Equal(line, []byte(".\r\n")) {
			return found, nil
		}
		keyword, _ := splitNNTPToken(string(line[:len(line)-2]))
		if strings.EqualFold(keyword, "STREAMING") {
			found = true
		}
	}
	return false, errors.New("downstream capability list too large")
}

func (c *outboundClient) writeChecks(ids []string) error {
	if err := c.conn.SetDeadline(time.Now().Add(outboundOfferTimeout)); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := c.writer.WriteString("CHECK " + id + "\r\n"); err != nil {
			return err
		}
	}
	return c.writer.Flush()
}

// streamResponses reports only responses belonging to the current window.
// Previously correlated responses remain valid if a later read fails.
func (c *outboundClient) streamResponses(command string, ids []string, report func(string, int) error) error {
	pending := make(map[string]bool, len(ids))
	for _, id := range ids {
		pending[id] = true
	}
	for len(pending) != 0 {
		code, text, err := c.response()
		if err != nil {
			return err
		}
		if command == "CHECK" && code != 238 && code != 431 && code != 438 ||
			command == "TAKETHIS" && code != 239 && code != 439 {
			return fmt.Errorf("unexpected downstream %s response (status %d)", command, code)
		}
		id, _ := splitNNTPToken(strings.TrimLeft(text, " \t"))
		if !pending[id] {
			return fmt.Errorf("uncorrelated downstream %s response (status %d)", command, code)
		}
		delete(pending, id)
		if err := report(id, code); err != nil {
			return err
		}
	}
	return nil
}
