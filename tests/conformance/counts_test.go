//go:build conformance

package conformance

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// LIST COUNTS (RFC 6048 section 2.2) at gonn and at INN: the same reply
// codes, lines of five fields, the shared groups listed alike, and at each
// site the numbers its GROUP reports and the status its LIST ACTIVE gives.
// The numbers themselves differ between the sites, so they are compared
// within a site only.

// isCountsLine reports whether a line has LIST COUNTS's format: name, high
// and low water marks, count, and status.
func isCountsLine(line string) bool {
	fields := strings.Fields(line)
	if len(fields) != 5 || strings.ContainsRune(line, '\t') {
		return false
	}
	for _, number := range fields[1:4] {
		if _, err := strconv.ParseInt(number, 10, 64); err != nil {
			return false
		}
	}
	return fields[4] != ""
}

func TestListCounts(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	sites := map[string]*Client{"gonn": setup.GonnReader(t), "INN": setup.INNReader(t)}
	for _, command := range []string{"LIST COUNTS", "LIST COUNTS local.*", "LIST COUNTS nothing.*"} {
		listed := map[string][]string{}
		for name, client := range sites {
			code, lines := listing(t, client, command, 215)
			check(t, fmt.Sprintf("%s at %s: code", command, name), code == 215, fmt.Sprintf("%d, want 215", code))
			for _, line := range lines {
				check(t, fmt.Sprintf("%s at %s: line format", command, name), isCountsLine(line), line)
			}
			for _, group := range groupNames(lines) {
				if slices.Contains(sharedGroups, group) {
					listed[name] = append(listed[name], group)
				}
			}
		}
		slices.Sort(listed["gonn"])
		slices.Sort(listed["INN"])
		check(t, command+": shared groups listed alike", slices.Equal(listed["gonn"], listed["INN"]),
			fmt.Sprintf("gonn %q, INN %q", listed["gonn"], listed["INN"]))
	}

	for name, client := range sites {
		_, active := listing(t, client, "LIST ACTIVE local.*", 215)
		status := map[string]string{}
		for _, line := range active {
			if fields := strings.Fields(line); len(fields) == 4 {
				status[fields[0]] = fields[3]
			}
		}
		for _, group := range sharedGroups {
			_, lines := listing(t, client, "LIST COUNTS "+group, 215)
			response, err := client.Command("GROUP " + group)
			if err != nil {
				t.Fatalf("GROUP %s at %s: %v", group, name, err)
			}
			// 211 count low high group, against name high low count status.
			selected := strings.Fields(response.String())
			want := ""
			if response.Code == 211 && len(selected) >= 5 {
				want = strings.Join([]string{group, selected[3], selected[2], selected[1], status[group]}, " ")
			}
			got := strings.Join(lines, "|")
			check(t, fmt.Sprintf("LIST COUNTS %s at %s: agrees with GROUP and LIST ACTIVE", group, name),
				len(lines) == 1 && strings.Join(strings.Fields(lines[0]), " ") == want,
				fmt.Sprintf("%q, want %q", got, want))
		}
	}
}
