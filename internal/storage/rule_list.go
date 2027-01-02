package storage

import (
	"fmt"
	"strings"

	"github.com/isotopp/gonn/internal/sitefile"
)

// RuleList is the reply of storage rule list: the configuration in effect, and the
// staged one, or nil if nothing is staged that would change it.
type RuleList struct {
	Active   ListedConfiguration  `json:"active"`
	Proposed *ListedConfiguration `json:"proposed"`
}

// ListedConfiguration is a storage configuration in rule list. The text has only its
// rules.
type ListedConfiguration struct {
	// Rules are in the order in which gonn asks them. The last one takes every group.
	Rules    []ListedRule       `json:"rules"`
	Metabufs []ListedMetabuf    `json:"metabufs"`
	Buffers  []ConfiguredBuffer `json:"buffers"`
}

// ListedRule is a storage rule in rule list. To is a metabuf, or trash.
type ListedRule struct {
	Name   string `json:"name"`
	Groups string `json:"groups"`
	To     string `json:"to"`
}

// ConfiguredBuffer is a buffer as storage.yaml or the proposal has it. A size that
// somebody wrote there by hand may be wrong.
type ConfiguredBuffer struct {
	Name               string `json:"name"`
	CapacityBytes      *int64 `json:"capacity_bytes"`
	CapacityBytesError string `json:"capacity_bytes_error,omitempty"`
	State              string `json:"state"` // active or retired.
	AutoRemove         bool   `json:"auto_remove"`
}

// ListRules lists the active storage configuration, and the proposed one when it
// differs.
func (m *Manager) ListRules() (RuleList, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	proposed, err := m.draft()
	if err != nil {
		return RuleList{}, err
	}
	return listRules(m.Active().Config, proposed), nil
}

func listRules(active, proposed Configuration) RuleList {
	list := RuleList{Active: listedConfiguration(active)}
	if !equalConfigurations(active, proposed) {
		staged := listedConfiguration(proposed)
		list.Proposed = &staged
	}
	return list
}

func listedConfiguration(cfg Configuration) ListedConfiguration {
	listed := ListedConfiguration{Rules: []ListedRule{}, Metabufs: []ListedMetabuf{}, Buffers: []ConfiguredBuffer{}}
	for _, rule := range cfg.Rules {
		listed.Rules = append(listed.Rules, ListedRule{Name: rule.Name, Groups: rule.Groups, To: rule.Destination})
	}
	for _, metabuf := range cfg.Metabufs {
		listed.Metabufs = append(listed.Metabufs, ListedMetabuf{Name: metabuf.Name, Members: append([]string{}, metabuf.Members...)})
	}
	for _, buffer := range cfg.Buffers {
		entry := ConfiguredBuffer{Name: buffer.Name, State: "active", AutoRemove: buffer.AutoRemove}
		if buffer.Retired {
			entry.State = "retired"
		}
		if size, err := sitefile.ParseCapacity(buffer.Size); err != nil {
			entry.CapacityBytesError = err.Error()
		} else {
			entry.CapacityBytes = &size
		}
		listed.Buffers = append(listed.Buffers, entry)
	}
	return listed
}

// Text has the active rules, and the proposed ones when a proposal differs from the
// active configuration.
func (l RuleList) Text() string {
	var out strings.Builder
	write := func(heading string, rules []ListedRule) {
		fmt.Fprintln(&out, heading)
		for _, rule := range rules {
			fmt.Fprintf(&out, "%s\t%s\t%s\n", rule.Name, rule.Groups, rule.To)
		}
	}
	write("active", l.Active.Rules)
	if l.Proposed != nil {
		write("proposed (awaiting sync)", l.Proposed.Rules)
	}
	return out.String()
}
