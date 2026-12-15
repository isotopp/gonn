package groups

import "fmt"

// Submission is the form in which a reader's post is mailed to a moderated
// group's moderator (RFC 5537 §3.5.1).
type Submission string

const (
	// SubmissionWrapped is the default: the mail holds the whole post as
	// application/news-transmission.
	SubmissionWrapped Submission = "wrapped"
	// SubmissionPlain mails the post itself.
	SubmissionPlain Submission = "plain"
)

// ParseSubmission reads a form as the operator writes it.
func ParseSubmission(text string) (Submission, error) {
	switch form := Submission(text); form {
	case SubmissionWrapped, SubmissionPlain:
		return form, nil
	}
	return "", fmt.Errorf("the submission form is %q, want wrapped or plain", text)
}

// SubmissionForm is the form the group's submissions are mailed in. It is
// empty for an unmoderated group.
func (g Group) SubmissionForm() Submission {
	if g.Moderated && g.Submission == "" {
		return SubmissionWrapped
	}
	return g.Submission
}

// WithModeration is the group with the moderation state given. A group
// that stays moderated keeps its submission form; one that is not
// moderated has none.
func (g Group) WithModeration(moderated bool) Group {
	g.Moderated = moderated
	if !moderated {
		g.Submission = ""
	}
	return g
}
