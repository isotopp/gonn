package pebblefs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"strconv"
	"strings"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
)

// Pebble takes a chunk of its log or of its manifest that is not valid for
// the end of the file. That is right after a power loss, which can tear what
// was not synced. But if the chunk was damaged later, Pebble drops it with
// all that follows, opens the database without an error, and deletes the file.
// The functions here tell the two apart before Pebble opens the database:
// what was synced must be whole.
//
// The manifest is synced after each record. So only its last record may be
// torn. For the log, see claim.

// ErrDamaged marks the error for a database with damaged files.
var ErrDamaged = errors.New("damaged")

// ErrInUse says that another process has the database open.
var ErrInUse = errors.New("in use by another process")

// Pebble writes both files in blocks. A chunk does not cross the end of a
// block, and has a header: a checksum of all that follows it, the length of
// the content, and a type. In the log, the number of the log comes after it.
// See package record of Pebble.
const (
	blockSize      = 32 << 10
	manifestHeader = 7
	logHeader      = manifestHeader + 4

	// The types in the manifest. Those in the log are higher by logTypes.
	fullChunk  = 1
	firstChunk = 2
	lastChunk  = 4
	logTypes   = 4
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// validChunk returns the type and the end of the chunk at the start of data,
// which is the rest of a block.
func validChunk(data []byte, header int) (kind byte, end int, ok bool) {
	if len(data) < header {
		return 0, 0, false
	}
	kind = data[6]
	end = header + int(binary.LittleEndian.Uint16(data[4:]))
	if kind < fullChunk || kind > lastChunk+logTypes || end > len(data) {
		return 0, 0, false
	}
	sum := crc32.Checksum(data[6:end], castagnoli)
	return kind, end, sum>>15|sum<<17+0xa282ead8 == binary.LittleEndian.Uint32(data)
}

// checkFiles returns an error that wraps ErrDamaged if the log or the manifest
// lacks something that was synced. It reads only, and the caller has the lock
// of the database.
func checkFiles(base vfs.FS, path string) error {
	names, err := base.List(path)
	if err != nil {
		return err
	}
	database, err := pebble.Peek(path, base)
	if err != nil {
		return err
	}
	if !database.Exists {
		// Pebble would make a new database here. It creates logs and tables
		// only after the marker that names the manifest.
		for _, name := range names {
			if strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".sst") {
				return fmt.Errorf("%w: there is %s, but no marker.manifest file that names the manifest", ErrDamaged, name)
			}
		}
		return nil
	}
	if err := checkManifest(base, database.ManifestFilename); err != nil {
		return err
	}
	return checkLog(base, path, names)
}

func checkManifest(base vfs.FS, path string) error {
	name := base.PathBase(path)
	file, err := base.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is missing", ErrDamaged, name)
	}
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	// A manifest is synced before a marker names it. The first one of a
	// database then has one record, and any other has two: the tables as they
	// were, and the change that led to the new manifest.
	records, synced := 0, 2
	if name == "MANIFEST-000001" {
		synced = 1
	}
	at := 0
	for at < len(data) {
		rest := data[at:min(at-at%blockSize+blockSize, len(data))]
		if len(rest) < manifestHeader {
			at += len(rest)
			continue
		}
		kind, size, ok := validChunk(rest, manifestHeader)
		if !ok {
			break
		}
		if kind == fullChunk || kind == lastChunk {
			records++
		}
		at += size
	}
	if records < synced || recordAfter(data, at) {
		return fmt.Errorf("%w: %s is not valid at byte %d", ErrDamaged, name, at)
	}
	return nil
}

// recordAfter reports whether a record of the manifest begins after the
// offset at, where no valid chunk is. The length of that chunk may be wrong,
// so a record is searched for at every byte.
func recordAfter(data []byte, at int) bool {
	for at++; at < len(data); at++ {
		rest := data[at:min(at-at%blockSize+blockSize, len(data))]
		if len(rest) < manifestHeader || rest[6] != fullChunk && rest[6] != firstChunk {
			continue
		}
		if _, _, ok := validChunk(rest, manifestHeader); ok {
			return true
		}
	}
	return false
}

// A claim says that a log was synced up to an offset. In the format that gonn
// uses, Pebble has no such note in the log, and the one of the newer format
// would be wrong (see format). So the Disk writes its own after each sync
// round, as a record that Pebble skips. It names the log, because it can end
// up in the next one, and a log that is used again still has old claims.
//
// Claims are found by their bytes, also behind damage. No article can smuggle
// one in: they begin with a line break, which no header value contains.
// One that the end of a block cuts in two is not found, so each is written twice
// in a row: a block cannot end in both. The log of a quiet site may have no other.
type claim struct {
	log    uint32 // the low bits of its number, as in the chunks
	synced int64
}

const (
	claimMark = "\r\n\x00gonn synced\x00"
	claimSize = len(claimMark) + 4 + 8 + 4
)

func (c claim) encode() []byte {
	b := append(make([]byte, 0, claimSize), claimMark...)
	b = binary.BigEndian.AppendUint32(b, c.log)
	b = binary.BigEndian.AppendUint64(b, uint64(c.synced))
	return binary.BigEndian.AppendUint32(b, crc32.Checksum(b, castagnoli))
}

// record is what the Disk writes into the log.
func (c claim) record() []byte { return append(c.encode(), c.encode()...) }

// findClaims calls found with each claim in data.
func findClaims(data []byte, found func(claim)) {
	for {
		i := bytes.Index(data, []byte(claimMark))
		if i < 0 || len(data)-i < claimSize {
			return
		}
		b := data[i : i+claimSize]
		data = data[i+len(claimMark):]
		if crc32.Checksum(b[:claimSize-4], castagnoli) == binary.BigEndian.Uint32(b[claimSize-4:]) {
			b = b[len(claimMark):]
			found(claim{binary.BigEndian.Uint32(b), int64(binary.BigEndian.Uint64(b[4:]))})
		}
	}
}

// logNumber returns the number of the log with this name.
func logNumber(name string) (uint64, bool) {
	digits, ok := strings.CutSuffix(name, ".log")
	n, err := strconv.ParseUint(digits, 10, 64)
	return n, ok && err == nil
}

// checkLog compares how far the last log is valid with how far it was synced.
//
// The logs before it were closed, and Pebble itself refuses to open the
// database if one that it needs does not end as a closed log does. Most of them
// it does not need: they are kept to be used again.
func checkLog(base vfs.FS, path string, names []string) error {
	last, name := uint64(0), ""
	for _, n := range names {
		if number, ok := logNumber(n); ok && number >= last {
			last, name = number, n
		}
	}
	if name == "" {
		return nil
	}
	synced := int64(0)
	valid, err := readLog(base, base.PathJoin(path, name), uint32(last), func(c claim) {
		if c.log == uint32(last) {
			synced = max(synced, c.synced)
		}
	})
	if err != nil {
		return err
	}
	if valid < synced {
		return fmt.Errorf("%w: %s is not valid at byte %d, but was synced up to byte %d", ErrDamaged, name, valid, synced)
	}
	return nil
}

// readLog returns the offset up to which the log is valid, and calls found
// with every claim in it, also behind that offset.
func readLog(base vfs.FS, path string, number uint32, found func(claim)) (valid int64, err error) {
	file, err := base.Open(path, vfs.SequentialReadsOption)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	block := make([]byte, blockSize)
	for intact := true; ; {
		n, err := io.ReadFull(file, block)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return 0, err
		}
		findClaims(block[:n], found)
		if intact {
			end := validLog(block[:n], number)
			valid += int64(end)
			intact = end == blockSize
		}
		if n < blockSize {
			return valid, nil
		}
	}
}

// validLog returns how much of a block of the log is valid.
func validLog(block []byte, number uint32) int {
	at := 0
	for {
		rest := block[at:]
		if len(rest) < logHeader {
			if len(block) == blockSize {
				return blockSize // Pebble fills the end of a block with zeros.
			}
			return at
		}
		// Pebble ends a log that it closes with an empty chunk, which has the
		// next number.
		if bytes.Equal(rest[:7], []byte{6: fullChunk + logTypes}) && binary.LittleEndian.Uint32(rest[7:]) == number+1 {
			return at + logHeader
		}
		kind, size, ok := validChunk(rest, logHeader)
		if !ok || kind <= logTypes || binary.LittleEndian.Uint32(rest[7:]) != number {
			return at
		}
		at += size
	}
}
