package site

// WebRule says whether the web admin interface may change a setting, and if not,
// why. Who takes over a session there can damage the news site, but must get no
// further and must not keep the operator out (ADR 0003 of the epic web-admin). A new
// setting has to say on which side it is. In doubt the web may not change it.
type WebRule int

const (
	webUnsaid WebRule = iota
	// WebMay is for a setting that the web may change.
	WebMay
	// WebAtRestart is for one that only a restart applies, so that config set does not
	// take it from anybody.
	WebAtRestart
	// WebNamesFile is for the name of a file that gonn reads or of a program that it
	// runs.
	WebNamesFile
	// WebGetsMailPassword is for where and as whom gonn logs in to send mail.
	WebGetsMailPassword
	// WebSendsMail is for the sender of the mail that gonn sends with its account.
	WebSendsMail
	// WebTrustsAddresses is for the addresses that may say whom a request comes from,
	// which the lockout after failed logins goes by.
	WebTrustsAddresses
)

// Refusal is why the web may not change a setting, as the end of a sentence, or empty
// if it may.
func (r WebRule) Refusal() string {
	switch r {
	case WebMay:
		return ""
	case WebAtRestart:
		return "it takes effect at a restart"
	case WebNamesFile:
		return "it names a file that gonn reads or a program that it runs"
	case WebGetsMailPassword:
		return "it decides where, or as whom, gonn logs in with its mail password"
	case WebSendsMail:
		return "gonn's mail account could then send mail in the name of others"
	case WebTrustsAddresses:
		return "whoever is trusted there can lock others out of the login, or avoid the lockout"
	}
	return "nobody has decided yet that it may"
}

// WebRefusal is why the web may not change the setting key, or empty if it may. An
// unknown key has no refusal, since Set refuses it for everybody.
func WebRefusal(key string) string {
	setting, found := lookupSetting(key)
	if !found {
		return ""
	}
	return setting.Web.Refusal()
}
