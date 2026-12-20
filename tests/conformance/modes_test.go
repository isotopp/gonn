//go:build conformance

package conformance

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// TestModes runs each mode sequence on one session at each site, and
// records a row per step. A step where gonn does not answer as US-02 and
// US-03 say fails the test; a difference from INN is a finding.
func TestModes(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	for _, sequence := range modeSequences {
		t.Run(sequence.name, func(t *testing.T) {
			t.Parallel()
			sites := modeSites(setup, sequence.transport)
			inn := runModeSequence(sites[0], sequence.steps)
			gonn := runModeSequence(sites[1], sequence.steps)
			for i, step := range sequence.steps {
				result, detail := modeRow(step, inn[i], gonn[i])
				name := "modes: " + sequence.name + ": " + step.name
				if result == resultFail {
					check(t, name, false, detail)
					continue
				}
				record(t, name, result, detail)
			}
		})
	}
}

func TestModeLabelsOf(t *testing.T) {
	lines := []string{"VERSION 2", "AUTHINFO USER", "reader", "LIST ACTIVE NEWSGROUPS", "MODE-READER", "READER", "", "IHAVE"}
	if got, want := strings.Join(modeLabelsOf(lines), " "), "AUTHINFO IHAVE MODE-READER READER"; got != want {
		t.Fatalf("modeLabelsOf = %q, want %q", got, want)
	}
}

func TestModeReplyString(t *testing.T) {
	for _, tc := range []struct {
		reply modeReply
		want  string
	}{
		{modeReply{code: 201}, "201"},
		{modeReply{code: 101, labels: []string{"MODE-READER", "STARTTLS"}}, "101 MODE-READER STARTTLS"},
		{modeReply{code: 101}, "101 (none of AUTHINFO IHAVE MODE-READER READER STARTTLS STREAMING)"},
		{modeReply{close: true, closed: true}, "closed"},
		{modeReply{close: true}, "open"},
		{modeReply{err: errors.New("EOF")}, "no reply: EOF"},
	} {
		if got := tc.reply.String(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.reply, got, tc.want)
		}
	}
}

func TestModeWant(t *testing.T) {
	capabilities := modeWant{codes: []int{101}, has: []string{"READER"}, lack: []string{"MODE-READER"}}
	closed := modeWant{closed: true}
	for _, tc := range []struct {
		want  modeWant
		reply modeReply
		met   bool
	}{
		{capabilities, modeReply{code: 101, labels: []string{"AUTHINFO", "READER"}}, true},
		{capabilities, modeReply{code: 101, labels: []string{"MODE-READER", "READER"}}, false},
		{capabilities, modeReply{code: 101, labels: []string{"AUTHINFO"}}, false},
		{capabilities, modeReply{code: 480, labels: []string{"READER"}}, false},
		{modeWant{codes: []int{200, 201}}, modeReply{code: 200}, true},
		{modeWant{codes: []int{201}}, modeReply{code: 201, err: errors.New("EOF")}, false},
		{closed, modeReply{close: true, closed: true}, true},
		{closed, modeReply{close: true}, false},
	} {
		if got := tc.want.met(tc.reply); got != tc.met {
			t.Errorf("%s met by %s: %v, want %v", tc.want, tc.reply, got, tc.met)
		}
	}
	if got, want := capabilities.String(), "101, with READER, without MODE-READER"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
	if got := closed.String(); got != "closed" {
		t.Errorf("String = %q, want closed", got)
	}
}

// gonn's own answer decides between FAIL and a comparison; INN's never
// fails the run.
func TestModeRow(t *testing.T) {
	step := modeStep{name: "MODE READER", source: "US-03", gonn: modeWant{codes: []int{201}}}
	for _, tc := range []struct {
		inn, gonn modeReply
		result    string
	}{
		{modeReply{code: 201}, modeReply{code: 201}, resultSame},
		{modeReply{code: 200}, modeReply{code: 201}, resultDiff},
		{modeReply{code: 502}, modeReply{code: 201}, resultDiff},
		{modeReply{code: 201}, modeReply{code: 200}, resultFail},
	} {
		result, detail := modeRow(step, tc.inn, tc.gonn)
		if result != tc.result {
			t.Errorf("INN %s, gonn %s: %s, want %s", tc.inn, tc.gonn, result, tc.result)
		}
		if want := "INN " + tc.inn.String() + "; gonn " + tc.gonn.String() + "; gonn wants 201 (US-03)"; detail != want {
			t.Errorf("detail %q, want %q", detail, want)
		}
	}
}

// Every sequence starts before login and names gonn's answer for every
// step, and the sites of each transport are the listeners of inn-setup.md.
func TestModeSequences(t *testing.T) {
	if len(modeSequences) != 4 {
		t.Fatalf("%d sequences", len(modeSequences))
	}
	for _, sequence := range modeSequences {
		if sequence.transport != "STARTTLS" && sequence.transport != "implicit TLS" {
			t.Errorf("%s: transport %q", sequence.name, sequence.transport)
		}
		for _, step := range sequence.steps {
			if step.name == "" || step.source == "" || step.run == nil || (step.gonn.codes == nil && !step.gonn.closed) {
				t.Errorf("%s: incomplete step %+v", sequence.name, step)
			}
		}
	}
	setup, err := loadSetup(writeSetupDir(t))
	if err != nil {
		t.Fatal(err)
	}
	plain, implicit := modeSites(setup, "STARTTLS"), modeSites(setup, "implicit TLS")
	if plain[0].name != "INN" || plain[1].name != "gonn" || implicit[1].peerUser != harnessUser || implicit[0].peerUser != innPeerUser {
		t.Fatalf("sites %+v, %+v", plain, implicit)
	}
}

// A connection the server closes counts as closed; one where it says
// more, or nothing in time, does not.
func TestClosedByServer(t *testing.T) {
	pipe := func(t *testing.T) (*Client, net.Conn) {
		clientConn, serverConn := net.Pipe()
		t.Cleanup(func() { clientConn.Close(); serverConn.Close() })
		return newClient(clientConn, time.Second), serverConn
	}
	client, server := pipe(t)
	server.Close()
	if !client.ClosedByServer(time.Second) {
		t.Error("closed connection: not closed")
	}
	client, server = pipe(t)
	go server.Write([]byte("200 still here\r\n"))
	if client.ClosedByServer(time.Second) {
		t.Error("connection with more output: closed")
	}
	client, _ = pipe(t)
	if client.ClosedByServer(50 * time.Millisecond) {
		t.Error("silent connection: closed")
	}
}
