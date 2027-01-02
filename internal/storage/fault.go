package storage

import (
	"errors"
	"fmt"

	"github.com/isotopp/gonn/internal/sitefile"
)

// Fault is an error of the storage with words for whoever must not see the paths of the
// server or the errors of its system. The words say what became of the storage. The
// error itself has all, for the commands, the journal and the log.
type Fault struct {
	Words string
	Err   error
}

func (f *Fault) Error() string { return f.Err.Error() }
func (f *Fault) Unwrap() error { return f.Err }

// notConfirmed returns the error for a change that is done, but that a power failure
// may undo: unsynced, from the save, matches sitefile.ErrNotSynced. It is nil if
// unsynced is. done says what was done.
func notConfirmed(done string, unsynced error) error {
	if unsynced == nil {
		return nil
	}
	return &Fault{done + ", but the disk did not confirm that this is saved, so a power failure may undo it", fmt.Errorf("%s: %w", done, unsynced)}
}

// saveRules requires mu. It saves cfg as storage.yaml. After an err, the file is as
// before. With unsynced, the new file is there, and so the next start of gonn goes by
// it: the caller puts cfg to use, deletes nothing that either file names, and returns
// notConfirmed.
func (m *Manager) saveRules(cfg Configuration) (unsynced, err error) {
	err = sitefile.UpdateYAML(sitefile.Path(m.site, rulesFilename), cfg)
	if errors.Is(err, sitefile.ErrNotSynced) {
		return err, nil
	}
	return nil, err
}

// wordsOf returns the words for a refusal: those of a Fault, or the error itself.
func wordsOf(err error) string {
	if fault, ok := errors.AsType[*Fault](err); ok {
		return fault.Words
	}
	return err.Error()
}
