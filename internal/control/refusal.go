package control

// Refusal is an error with which gonn refuses a request for a reason that the
// operator can act on. Its cause may be an error of the disk or the system. A
// command shows both, since whoever runs one can read the log too. The web shows
// only the words, which must say enough without the cause.
type Refusal struct {
	Words string
	Cause error // Or nil.
	// Line is the line that is wrong in the text that was sent, from 1, or 0.
	Line int
}

func (r *Refusal) Error() string {
	if r.Cause == nil {
		return r.Words
	}
	return r.Words + ": " + r.Cause.Error()
}

func (r *Refusal) Unwrap() error { return r.Cause }
