package nntp_test

import (
	"slices"
	"strings"
	"testing"
)

func TestCommandLines(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.dial(false)

	// Commands are case-insensitive.
	if caps := c.doBlock("capabilities", "101 Capability list follows"); !slices.Contains(caps, "VERSION 2") {
		t.Fatalf("lower-case CAPABILITIES listed %q", caps)
	}
	for _, line := range []string{
		"CAPABILITIES\n",                       // No CR.
		"CAPA\rBILITIES\r\n",                   // CR inside the line.
		"CAPABILITIES\x00\r\n",                 // NUL.
		"QUIT \x00\r\n",                        // A malformed QUIT is not a QUIT.
		"AUTHINFO USER fixture\x00name\r\n",    // AUTHINFO is not exempt.
		"STARTTLS\x00\r\n",                     // Nor STARTTLS.
		"CAPABILITIES \r\r\n",                  // CR before the CRLF.
		"MODE STREAM\rCAPABILITIES\r\n",        // Two commands in one line.
		"IHAVE <id@example.net>\x00\r\n",       // Not offered.
		"CHECK <id@example.net>\x00\r\n",       // Nor checked.
		"\x00\r\n",                             // Nothing but NUL.
		"CAPABILITIES VERSION\x00 \r\n",        // NUL in an argument.
		"CAPABILITIES " + "\x00" + "IHAVE\r\n", // NUL before an argument.
	} {
		c.write(line)
		c.expectLine("501 Invalid command line")
	}

	// The limit is 512 bytes with the CRLF. QUIT ignores trailing blanks,
	// so a 513-byte QUIT is refused and a 512-byte one ends the session.
	c.write("QUIT" + strings.Repeat(" ", 507) + "\r\n")
	c.expectLine("501 Command too long")
	// AUTHINFO lines may be longer: the reply is the plain-text refusal.
	c.write("AUTHINFO PASS " + strings.Repeat("p", 600) + "\r\n")
	c.expectLine("483 Encryption required")
	c.do("QUIT extra", 501)
	c.write("QUIT" + strings.Repeat(" ", 506) + "\r\n")
	c.expectLine("205 Connection closing")
	c.expectClosed()
}

// A line that does not fit the session's read buffer ends the session after
// a 501: the rest of the line cannot be told from a new command. Every
// session has transit's 64 KiB buffer, also in reader mode, where a line
// of 8 KiB is only too long.
func TestLineLongerThanTheReadBufferEndsTheSession(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	for _, m := range modes {
		t.Run(string(m), func(t *testing.T) {
			c := s.session(m, encryptedState)
			c.write("CAPABILITIES " + strings.Repeat("x", 8<<10) + "\r\n")
			c.expectLine("501 Command too long")
			wait := c.writeAsync("CAPABILITIES " + strings.Repeat("x", 64<<10) + "\r\n")
			c.expectLine("501 Command too long")
			c.expectClosed()
			_ = wait() // The session stopped reading; the write fails.
		})
	}
}

// A malformed or long TAKETHIS line ends the session: its article follows,
// and could not be told from commands.
func TestMalformedTakeThisEndsTheSession(t *testing.T) {
	for name, line := range map[string]string{
		"NUL":       "TAKETHIS <id@example.net>\x00\r\n",
		"too long":  "TAKETHIS <" + strings.Repeat("i", 510) + "@example.net>\r\n",
		"plaintext": "TAKETHIS <id@example.net>\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			c := newTestSite(t, siteOptions{}).dial(false)
			c.write(line)
			c.expect(map[bool]int{true: 483, false: 501}[name == "plaintext"])
			c.expectClosed()
		})
	}
}

func TestStartTLS(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.dial(false)
	c.do("STARTTLS now", 501)
	c.startTLS()
	c.do("STARTTLS", 502)
	c.do("QUIT", 205)

	// Bytes sent behind STARTTLS were read before the handshake. They
	// must not become commands on the encrypted stream.
	c = s.dial(false)
	c.write("STARTTLS\r\nCAPABILITIES\r\n")
	c.expectLine("580 Cannot initiate TLS")
	c.expectClosed()

	c = s.dial(true)
	c.do("STARTTLS", 502)
}

func TestCapabilityKeyword(t *testing.T) {
	c := newTestSite(t, siteOptions{}).dial(false)
	for _, keyword := range []string{"AUTHINFO", "abc", "X-1.2", "  READER  "} {
		c.write("CAPABILITIES " + keyword + "\r\n")
		c.expect(101)
		c.block()
	}
	for _, keyword := range []string{"ab", "1abc", "foo bar", "A_B", "IHAVE,X"} {
		c.write("CAPABILITIES " + keyword + "\r\n")
		c.expectLine("501 Invalid capability keyword")
	}
}

// Before TLS, every command but CAPABILITIES, HELP, QUIT, STARTTLS and MODE
// READER is refused with 483, in both modes.
func TestEncryptionRequired(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	for _, m := range modes {
		t.Run(string(m), func(t *testing.T) {
			c := s.session(m, plainState)
			for _, command := range []string{
				"AUTHINFO USER " + feedUser, "AUTHINFO PASS " + feedSecret, "IHAVE <id@example.net>",
				"CHECK <id@example.net>", "MODE STREAM", "GROUP " + carriedGroup, "LIST",
				"POST", "ARTICLE 1", "UNKNOWN",
			} {
				c.do(command, 483)
			}
			c.exchange("MODE READER", "201 Reader mode, posting prohibited")
			c.do("QUIT", 205)
		})
	}
}
