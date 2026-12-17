package peerqueue

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The progress of a segment is a line in a file beside it: a checksum, the
// offset before which everything is settled, and the offsets of the entries for
// which that is not true. The file is not synced. If it is lost, or older than
// the segment, settled entries are offered again, and nothing else happens.

const progressSuffix = ".progress"

// newProgress is the name of a progress file until it is complete. As there is
// no segment of that name, Open deletes one that a crash left.
const newProgress = "new" + progressSuffix

func (s *segment) progressPath() string {
	return strings.TrimSuffix(s.path(), segmentSuffix) + progressSuffix
}

func (s *segment) writeProgress(write func(*os.File, []byte) (int, error)) error {
	text := strconv.AppendInt(nil, s.next, 10)
	for _, sequence := range slices.Sorted(maps.Keys(s.held)) {
		text = strconv.AppendInt(append(text, ' '), sequence-s.number, 10)
	}
	path := filepath.Join(s.dir, newProgress)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = write(file, fmt.Appendf(nil, "%08x %s\n", crc32.ChecksumIEEE(text), text))
	if err = errors.Join(err, file.Close()); err == nil {
		err = os.Rename(path, s.progressPath())
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// readProgress returns what writeProgress wrote. Without a complete file it
// returns that nothing is settled.
func (s *segment) readProgress() (next int64, unsettled map[int64]bool, ok bool) {
	data, err := os.ReadFile(s.progressPath())
	if err != nil {
		return 0, nil, false
	}
	checksum, text, _ := strings.Cut(strings.TrimSuffix(string(data), "\n"), " ")
	if checksum != fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(text))) {
		return 0, nil, false
	}
	unsettled = map[int64]bool{}
	for i, field := range strings.Fields(text) {
		offset, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return 0, nil, false
		}
		if i == 0 {
			next = offset
		} else {
			unsettled[offset] = true
		}
	}
	return next, unsettled, true
}

// removeOldProgress deletes the progress files in dir that belong to none of the
// segments, so that none is ever used for another segment.
func removeOldProgress(dir string, segments []*segment) error {
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, file := range files {
		path := filepath.Join(dir, file.Name())
		if strings.HasSuffix(path, progressSuffix) &&
			!slices.ContainsFunc(segments, func(s *segment) bool { return s.progressPath() == path }) {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	return nil
}
