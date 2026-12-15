//go:build conformance

package conformance

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestModeratedPost posts to a moderated group at each site without
// Approved. Both accept the post for the moderator (RFC 5537 section 3.5
// step 7), neither publishes it, and gonn mails it to the address INN uses.
func TestModeratedPost(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	for name, site := range map[string]*Client{"gonn": setup.GonnReader(t), "INN": setup.INNReader(t)} {
		id, article := testArticle(moderatedGroup, "forwarded-"+name)
		response := post(t, site, article)
		check(t, name+": POST to a moderated group is taken for the moderator", response.Code == 240, response.String())
		response, err := site.Command("STAT " + id)
		check(t, name+": the post is not published", err == nil && response.Code == 430, fmt.Sprintf("%v %v", response, err))
		if name == "gonn" {
			mailed := ""
			for _, message := range runMail.Messages() {
				if message.To == moderatorAddress {
					mailed = message.To
				}
			}
			check(t, "gonn: the mail goes to the address of INN's list", mailed == moderatorAddress, mailed)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		known, err := setup.INN.InHistory(ctx, id)
		cancel()
		check(t, "INN: the post is not in the history", err == nil && !known, fmt.Sprintf("%v %v", known, err))
	}
}
