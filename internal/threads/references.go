package threads

// References returns the message IDs that Build takes from the values of an
// article's References and In-Reply-To headers, the parent last. There are
// at most 30, of at most 250 characters each, whatever the headers hold.
func References(references, inReplyTo string) []string {
	return appendReferences(nil, &Article{References: references, InReplyTo: inReplyTo})
}
