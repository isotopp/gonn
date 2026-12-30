package storage

import "errors"

// Fault is an error of the storage with words for whoever must not see the paths of the
// server or the errors of its system. The words say what became of the storage. The
// error itself has all, for the commands, the journal and the log.
type Fault struct {
	Words string
	Err   error
}

func (f *Fault) Error() string { return f.Err.Error() }
func (f *Fault) Unwrap() error { return f.Err }

// wordsOf returns the words for a refusal: those of a Fault, or the error itself.
func wordsOf(err error) string {
	if fault, ok := errors.AsType[*Fault](err); ok {
		return fault.Words
	}
	return err.Error()
}
