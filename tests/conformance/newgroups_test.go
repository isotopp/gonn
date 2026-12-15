//go:build conformance

package conformance

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// NEWGROUPS (RFC 3977 section 7.3) and LIST ACTIVE.TIMES (section 7.6.4)
// at gonn and at INN: the same reply codes, and lines in the formats the
// RFC gives. Both sites carry the shared local.* groups of inn-setup.md.

// sharedGroups are carried by both sites.
var sharedGroups = []string{"local.blocked", "local.one", "local.two"}

// listing sends a command and returns its code and, for a multi-line
// reply with code want, its lines. A single-line reply, such as the 501
// some rows expect, has no lines to read.
func listing(t *testing.T, client *Client, command string, want int) (int, []string) {
	t.Helper()
	response, err := client.Command(command)
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	if response.Code != want || !multiLine(command, response.Code) {
		return response.Code, nil
	}
	lines, err := client.ReadLines()
	if err != nil {
		t.Fatalf("%s: read lines: %v", command, err)
	}
	return response.Code, lines
}

// isActiveLine reports whether a line has LIST ACTIVE's format (section
// 7.6.3): name, high and low water marks, and status.
func isActiveLine(line string) bool {
	fields := strings.Fields(line)
	if len(fields) != 4 {
		return false
	}
	for _, number := range fields[1:3] {
		if _, err := strconv.ParseInt(number, 10, 64); err != nil {
			return false
		}
	}
	return fields[3] != ""
}

// isActiveTimesLine reports whether a line has LIST ACTIVE.TIMES's format:
// name, seconds since 1970, and creator.
func isActiveTimesLine(line string) bool {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return false
	}
	seconds, err := strconv.ParseInt(fields[1], 10, 64)
	return err == nil && seconds > 0
}

func groupNames(lines []string) []string {
	var names []string
	for _, line := range lines {
		name, _, _ := strings.Cut(line, " ")
		names = append(names, name)
	}
	return names
}

func TestNewgroupsAndActiveTimes(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	sites := map[string]*Client{"gonn": setup.GonnReader(t), "INN": setup.INNReader(t)}
	for _, test := range []struct {
		command string
		code    int
		format  func(string) bool
	}{
		{"NEWGROUPS 19700101 000000 GMT", 231, isActiveLine},
		{"NEWGROUPS 700101 000000 GMT", 231, isActiveLine},
		{"NEWGROUPS 19700101 000000", 231, isActiveLine},
		{"NEWGROUPS 20991231 235959 GMT", 231, isActiveLine},
		{"NEWGROUPS 2026", 501, nil},
		{"NEWGROUPS 20261301 000000 GMT", 501, nil},
		{"NEWGROUPS 20261201 000000 UTC", 501, nil},
		{"LIST ACTIVE.TIMES", 215, isActiveTimesLine},
		{"LIST ACTIVE.TIMES local.*", 215, isActiveTimesLine},
		{"LIST ACTIVE.TIMES nothing.*", 215, isActiveTimesLine},
	} {
		listed := map[string][]string{}
		for name, client := range sites {
			code, lines := listing(t, client, test.command, test.code)
			check(t, fmt.Sprintf("%s at %s: code", test.command, name), code == test.code,
				fmt.Sprintf("%d, want %d", code, test.code))
			for _, line := range lines {
				check(t, fmt.Sprintf("%s at %s: line format", test.command, name), test.format(line), line)
			}
			for _, group := range groupNames(lines) {
				if slices.Contains(sharedGroups, group) {
					listed[name] = append(listed[name], group)
				}
			}
		}
		slices.Sort(listed["gonn"])
		slices.Sort(listed["INN"])
		check(t, test.command+": shared groups listed alike", slices.Equal(listed["gonn"], listed["INN"]),
			fmt.Sprintf("gonn %q, INN %q", listed["gonn"], listed["INN"]))
	}
}
