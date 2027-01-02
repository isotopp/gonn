package spamdesk

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/spamrules"
)

// A try of a rule can take minutes, so for the command it is many requests, each for a
// part of the articles, the latest first (TryPart). The desk keeps nothing in between: a
// client that is gone sends no more of them, and the hits show as they are found. The web
// has jobs for that, so there the whole try is one action (TryAll), made of the same parts.
const (
	// MaxTriedDays is ten years.
	MaxTriedDays = 3650
	// partTime is how long the desk works on one part, including its rests, and
	// tryHits how many hits a reply has at most.
	partTime = 500 * time.Millisecond
	tryHits  = 1000
	// tryPage is how many articles are looked up at a time.
	tryPage = 500
	// tryPiece is how long the desk works before it gives way to filing, and
	// tryRest how many times as long it rests at most. A share of a tenth, as the
	// header file has, cost the fastest feed about a tenth too. That is far more
	// than the CPU time.
	tryPiece = 10 * time.Millisecond
	tryRest  = 50
	// tryLook is how long the desk watches the filing before it begins a part. In
	// less time, a pause between two batches looks like an idle site.
	tryLook = 50 * time.Millisecond
)

// TriedRule is the rule to try: one of the operator's by its name, or else one that is
// described.
type TriedRule struct {
	Name      string
	Described spamrules.Rule
}

// Part says which part of a try is wanted.
type Part struct {
	// Since is the arrival of the oldest articles, and Before is that of the part before,
	// or 0.
	Since  time.Time
	Before int64
	// Limit is how many hits are enough, or 0 for as many as a reply has.
	Limit int
}

// Try is the reply to a part of a try, and in the end the whole try.
type Try struct {
	// Rule has no name if the command described it.
	Rule  spamrules.Rule `json:"rule"`
	Since time.Time      `json:"since"`
	// Articles is how many articles gonn looked at. Exempt of them are left out by
	// the filter, and Unreadable could not be read.
	Articles   int `json:"articles"`
	Exempt     int `json:"exempt"`
	Unreadable int `json:"unreadable"`
	// BackTo is when the last of them arrived, or null without any. If Complete is
	// false, gonn did not look at the older ones.
	BackTo   *time.Time `json:"back_to"`
	Complete bool       `json:"complete"`
	Found    int        `json:"found"`
	Hits     []TriedHit `json:"hits"`
	// Before is the history ID below which the next part goes on. The end of a try
	// has none.
	Before int64 `json:"before,omitempty"`
}

// TriedHit is an article that the rule fits.
type TriedHit struct {
	Time      time.Time `json:"time"`
	MessageID string    `json:"message_id"`
	// Groups are those in which the article is.
	Groups  []string `json:"groups"`
	Sender  string   `json:"sender"`
	Subject string   `json:"subject"`
}

// Add adds the numbers of the next part.
func (t *Try) Add(part Try) {
	if t.Rule.Field == "" { // The later parts lack the name.
		t.Rule = part.Rule
	}
	t.Complete = part.Complete
	t.Articles += part.Articles
	t.Exempt += part.Exempt
	t.Unreadable += part.Unreadable
	t.Found += part.Found
	if part.BackTo != nil {
		t.BackTo = part.BackTo
	}
}

// Text is the end of the text form: how many articles gonn looked at, and how far
// back it came.
func (t Try) Text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "hits: %d; looked at %d articles that arrived since %s\n", t.Found, t.Articles, t.reached().Local().Format(time.DateTime))
	if t.Exempt > 0 {
		fmt.Fprintf(&out, "%d of them cannot be hit, since all carried groups that they name are moderated (spam.exempt-moderated)\n", t.Exempt)
	}
	if t.Unreadable > 0 {
		fmt.Fprintf(&out, "%d more could not be read\n", t.Unreadable)
	}
	if !t.Complete {
		fmt.Fprintf(&out, "stopped there; the try was to go back to %s\n", t.Since.Local().Format(time.DateTime))
	}
	return out.String()
}

// reached is how far back the try came.
func (t Try) reached() time.Time {
	switch {
	case t.Complete:
		return t.Since
	case t.BackTo == nil:
		return time.Now()
	}
	return *t.BackTo
}

// TryAll tries a rule on all articles of so many days. It reports each hit when it finds
// it, and after each part how many articles it looked at (control.ReporterOf). The reply
// has no hits, since there can be any number.
func (d *Desk) TryAll(ctx context.Context, rule TriedRule, days int) (Try, error) {
	if days < 1 || days > MaxTriedDays {
		return Try{}, fmt.Errorf("the days must be 1 to %d", MaxTriedDays)
	}
	report := control.ReporterOf(ctx)
	whole := Try{Since: time.Now().AddDate(0, 0, -days).UTC()}
	for !whole.Complete {
		part, err := d.tryPart(ctx, rule, Part{Since: whole.Since, Before: whole.Before}, func(hit TriedHit) { report.Result(hit) })
		whole.Add(part)
		report.Progress(int64(whole.Articles), 0)
		if err != nil {
			return Try{}, err
		}
		whole.Before = part.Before
	}
	whole.Hits = []TriedHit{}
	return whole, nil
}

// TryPart does a part of a try.
func (d *Desk) TryPart(ctx context.Context, rule TriedRule, part Part) (Try, error) {
	return d.tryPart(ctx, rule, part, nil)
}

// tryPart gives each hit to found at once, unless that is nil. Then the reply has none,
// and there is no limit. With an error, the numbers are those up to there.
//
// It takes the lock of the rules only to look one up, and no lock that filing needs. It
// reads one article after the other, and rests in between the more, the more is filed
// meanwhile.
func (d *Desk) tryPart(ctx context.Context, rule TriedRule, part Part, found func(TriedHit)) (Try, error) {
	try := Try{Rule: rule.Described, Since: part.Since, Before: part.Before, Hits: []TriedHit{}}
	limit := tryHits
	if part.Limit > 0 {
		limit = min(limit, part.Limit)
	}
	if rule.Name != "" {
		var err error
		if try.Rule, err = d.rules.named(rule.Name); err != nil {
			return Try{}, err
		}
	}
	rules, err := spamrules.Alone(try.Rule)
	if err != nil {
		return Try{}, err
	}
	catalogue, identity := d.admission.Groups(), d.pathIdentity()
	filed, err := d.articles.LastID(ctx)
	if err != nil {
		return Try{}, err
	}
	began := time.Now()
	if err := pause(ctx, tryLook); err != nil {
		return Try{}, err
	}
	piece, counted := time.Now(), began
	for {
		page, next, err := d.articles.ArrivalsSince(ctx, try.Since, try.Before, tryPage)
		if err != nil {
			return try, err
		}
		for _, arrival := range page {
			if err := ctx.Err(); err != nil {
				return try, err
			}
			try.Before = arrival.HistoryID
			// The operator knows of the copies in the own groups.
			if !inOwnGroup(catalogue, arrival.Groups) {
				raw, err := d.storage.ReadArticle(arrival.Token)
				if raw != nil || err != nil { // Else it is overwritten.
					arrived := arrival.ArrivedAt.UTC()
					try.BackTo = &arrived
					if d.look(&try, rules, arrival.MessageID, arrival.Groups, raw, err, identity) && found != nil {
						found(try.Hits[0])
						try.Hits = try.Hits[:0]
					}
				}
			}
			if took := time.Since(piece); took >= tryPiece {
				last, err := d.articles.LastID(ctx)
				if err != nil {
					return try, err
				}
				rest := headerfollow.Rest(took, last-filed, time.Since(counted), tryRest)
				filed, counted = last, time.Now()
				if err := pause(ctx, rest); err != nil {
					return try, err
				}
				piece = time.Now()
			}
			if (found == nil && try.Found >= limit) || time.Since(began) >= partTime {
				return try, nil
			}
		}
		if next == 0 {
			try.Complete, try.Before = true, 0
			return try, nil
		}
		try.Before = next
	}
}

func pause(ctx context.Context, length time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(length):
		return nil
	}
}

// look tries the rule on one article, which arrived at BackTo. failed is why it
// could not be read, or nil. The result says whether it is a hit.
func (d *Desk) look(t *Try, rules spamrules.Rules, id string, filed []string, raw []byte, failed error, identity string) bool {
	var fits, exempt bool
	if failed == nil {
		fits, exempt, failed = d.admission.TrySpamRules(rules, raw, identity, *t.BackTo)
	}
	if failed != nil {
		t.Unreadable++
		return false
	}
	t.Articles++
	if exempt {
		t.Exempt++
	}
	if !fits {
		return false
	}
	sender, subject := senderAndSubject(raw)
	t.Found++
	t.Hits = append(t.Hits, TriedHit{
		Time: *t.BackTo, MessageID: id, Groups: filed,
		Sender: sender, Subject: subject,
	})
	return true
}

// inOwnGroup reports whether an article is only in junk or spam, as own groups.
func inOwnGroup(catalogue groups.Catalogue, filed []string) bool {
	if len(filed) != 1 || !groups.IsOwn(filed[0]) {
		return false
	}
	_, carried := catalogue.Lookup(filed[0])
	return !carried
}
