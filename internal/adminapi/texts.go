package adminapi

// The two texts that an operator writes as a whole, and the check of the mail server,
// which the first of them needs. The state of a text is the reply of its show action. It
// also says whether somebody has changed the file and gonn has not read that, so such an
// edit changes the mark too.

func textKind(name, action string) kind {
	return kind{name: name, single: true, actions: []string{action}, state: func(c *call, _ string) (any, error) { return c.run(action) }}
}

var (
	moderatorsList = textKind("moderators list", "moderators.show")
	motd           = textKind("message of the day", "motd.show")
)

func registerModerators(s *Service) {
	handle(s, "GET /moderators", show(moderatorsList))
	handle(s, "PUT /moderators", act("moderators.set", wholeText), changes(moderatorsList))
	handle(s, "POST /moderators/clear", act("moderators.clear", noArguments), changes(moderatorsList))
	handle(s, "POST /moderators/address", act("moderators.address", func(_ *call, in addressQuestion) []string {
		if in.Text == nil {
			return []string{in.Group}
		}
		return []string{in.Group, *in.Text}
	}))
	handle(s, "POST /mail/check", job("mail.check", func(_ *call, in mailCheck) []string {
		if in.To == "" {
			return nil
		}
		return []string{in.To}
	}))
}

func registerMotd(s *Service) {
	handle(s, "GET /motd", show(motd))
	handle(s, "PUT /motd", act("motd.set", wholeText), changes(motd))
	handle(s, "POST /motd/clear", act("motd.clear", noArguments), changes(motd))
}

type textInput struct {
	Text string `json:"text"`
}

func wholeText(_ *call, in textInput) []string { return []string{in.Text} }

// addressQuestion asks where posts to a group go, by the list in use, or by Text if that
// is there.
type addressQuestion struct {
	Group string  `json:"group"`
	Text  *string `json:"text"`
}

type mailCheck struct {
	// To gets a test message. Without it, gonn only logs in.
	To string `json:"to"`
}
