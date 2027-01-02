package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/storage"
)

// registerStorage has the calls for the metabufs, their buffers and the rules. Read-only
// accounts have the sizes in GET /stats and the past in GET /metrics/history. The rules
// say which groups the site keeps for how long, which is configuration and no statistics.
func registerStorage(s *Service) {
	handle(s, "GET /storage", do(getStorage, "stats", "storage.rule.list"))
	registerStorageChanges(s)
}

// storageAnswer joins what gonn stats and gonn storage rule list say.
type storageAnswer struct {
	// Metabufs are those in effect, in their order.
	Metabufs []metabufState `json:"metabufs"`
	// Rules is null if the staged changes cannot be read. RulesError then has the words
	// of the command.
	Rules      *storage.RuleList `json:"rules"`
	RulesError string            `json:"rules_error,omitempty"`
}

// metabufState is a metabuf as gonn stats has it, with its buffers in their order.
type metabufState struct {
	storage.MetabufStats
	// SizeBytes is what articles in the active buffers can fill, and UsedBytes what
	// they fill now.
	SizeBytes int64         `json:"size_bytes"`
	UsedBytes int64         `json:"used_bytes"`
	Keeps     storage.Keeps `json:"keeps"`
	Buffers   []bufferState `json:"buffers"`
}

type bufferState struct {
	storage.BufferStats
	// Missing is set if a metabuf names the buffer and gonn does not have it. All but
	// the name is empty then.
	Missing bool `json:"missing,omitempty"`
	// Failed is the error that made gonn give the buffer up until a restart.
	Failed string `json:"failed,omitempty"`
}

func getStorage(c *call, _ none) (any, error) {
	data, err := c.run("stats")
	if err != nil {
		return nil, err
	}
	var stats siteStats
	if err := json.Unmarshal(data, &stats); err != nil {
		return nil, err
	}
	answer := storageAnswer{Metabufs: stats.metabufs()}
	c.service.estimate(c.Context(), answer.Metabufs)

	var refusal *control.Refusal
	data, err = c.run("storage.rule.list")
	switch {
	case errors.As(err, &refusal):
		answer.RulesError = refusal.Words
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &answer.Rules); err != nil {
			return nil, err
		}
	}
	return answer, nil
}

// siteStats is what this file needs of gonn stats.
type siteStats struct {
	Admission struct {
		Failed []struct {
			Store string `json:"store"`
			Error string `json:"error"`
		} `json:"failed"`
	} `json:"admission"`
	Storage storage.Stats `json:"storage"`
}

func (s siteStats) metabufs() []metabufState {
	failed := map[string]string{}
	for _, store := range s.Admission.Failed {
		if name, buffer := strings.CutPrefix(store.Store, "cycbuff:"); buffer {
			failed[name] = store.Error
		}
	}
	buffers := map[string]storage.BufferStats{}
	for _, buffer := range s.Storage.Buffers {
		buffers[buffer.Name] = buffer
	}
	all := []metabufState{}
	for _, metabuf := range s.Storage.Metabufs {
		state := metabufState{MetabufStats: metabuf, Buffers: []bufferState{}}
		for _, name := range metabuf.Members {
			buffer, found := buffers[name]
			if !found {
				buffer.Name = name
			}
			state.Buffers = append(state.Buffers, bufferState{BufferStats: buffer, Missing: !found, Failed: failed[name]})
			if buffer.State == "active" {
				state.SizeBytes += buffer.DataBytes
				state.UsedBytes += buffer.UsedBytes
			}
		}
		all = append(all, state)
	}
	return all
}

// estimate fills in how long each metabuf keeps articles. Without a history it says so.
// If that cannot be read, GET /attention has the reason, and the rest is of use.
func (s *Service) estimate(ctx context.Context, metabufs []metabufState) {
	now := time.Now()
	fills := make([]storage.MetabufFill, len(metabufs))
	for i, metabuf := range metabufs {
		fills[i] = storage.MetabufFill{Name: metabuf.Name, Size: metabuf.SizeBytes, Used: metabuf.UsedBytes,
			Retired: slices.ContainsFunc(metabuf.Buffers, func(b bufferState) bool { return b.State == "retired" })}
	}
	history, err := s.options.History(ctx, storage.KeepsQuery(fills, now))
	if err != nil {
		history.Lines = nil
	}
	for i, keeps := range storage.EstimateKeeps(fills, history, now) {
		metabufs[i].Keeps = keeps
	}
}
