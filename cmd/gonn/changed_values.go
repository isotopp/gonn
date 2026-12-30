package main

import (
	"slices"
	"strconv"
	"strings"

	"gonn/internal/control"
	"gonn/internal/management"
	"gonn/internal/peers"
	"gonn/internal/reader"
	"gonn/internal/storage"
)

// valuesOf has the actions whose entries in the journal say what was changed, each with a
// function that reads the present values of the thing that the action is about. It
// returns none if there is no such thing. perform calls it before and after the action,
// under the daemon's mutex if the action runs under it. What the mutex guards is only for
// those. peer.remove notes its values itself.
//
// For the others, another change of the same thing can come beside the action, such as one
// by a control message. Then the values can be those of both.
//
// A password, or what is stored for one, must be a Value that is Secret.
var valuesOf = map[string]func(call) []control.Value{
	"config.set": settingValues,

	"admin.rotate": adminValues, "admin.access": adminValues, "admin.enable": adminValues, "admin.disable": adminValues, "admin.remove": adminValues,

	"user.rotate": readerValues, "user.groups": readerValues, "user.moderates": readerValues, "user.limit": readerValues,
	"user.enable": readerValues, "user.disable": readerValues, "user.remove": readerValues,

	"peer.pause": peerValues, "peer.resume": peerValues, "peer.spam": peerValues,
	"peer.inbound.set": peerValues, "peer.inbound.remove": peerValues, "peer.outbound.set": peerValues, "peer.outbound.remove": peerValues,
	"peer.legacy.inbound.set": peerValues, "peer.legacy.inbound.remove": peerValues,
	"peer.legacy.outbound.set": peerValues, "peer.legacy.outbound.remove": peerValues,
	"peer.user.add": peerValues, "peer.user.rotate": peerValues, "peer.user.remove": peerValues,
	"peer.subscription.limit": peerValues, "peer.subscription.request": peerValues,

	"group.add": groupValues, "group.moderate": groupValues, "group.describe": groupValues, "group.remove": groupValues,

	"controlkey.pattern": controlKeyValues, "controlkey.enable": controlKeyValues, "controlkey.disable": controlKeyValues, "controlkey.remove": controlKeyValues,

	"spam.rule.set": spamRuleValues, "spam.rule.remove": spamRuleValues,

	"storage.rule.set": storageRuleValues, "storage.rule.remove": storageRuleValues,
}

// firstArg is the thing that an action is about, or empty.
func firstArg(c call) string {
	if len(c.Args) == 0 {
		return ""
	}
	return c.Args[0]
}

func yesNo(yes bool) string {
	if yes {
		return "yes"
	}
	return "no"
}

func settingValues(c call) []control.Value {
	value, known := c.s.file.ValueOf(firstArg(c))
	if !known {
		return nil
	}
	return []control.Value{{Text: value, Secret: control.SoundsSecret(firstArg(c))}}
}

func adminValues(c call) []control.Value {
	admin, found := c.s.admins.Accounts()[firstArg(c)]
	if !found {
		return nil
	}
	return []control.Value{
		{Name: "access", Text: string(admin.Access)}, {Name: "enabled", Text: yesNo(!admin.Disabled)},
		{Name: "password", Text: admin.Verifier, Secret: true},
	}
}

func readerValues(c call) []control.Value {
	account, found := c.s.readers[firstArg(c)]
	if !found {
		return nil
	}
	limit := func(own *int) string {
		if own == nil {
			return reader.SiteLimit
		}
		return strconv.Itoa(*own)
	}
	return []control.Value{
		{Name: "groups", Text: account.Groups, List: true}, {Name: "moderates", Text: account.Moderates, List: true},
		{Name: "posts", Text: limit(account.PostsPerHour)}, {Name: "moderated-posts", Text: limit(account.ModeratedPostsPerHour)},
		{Name: "enabled", Text: yesNo(!account.Disabled)}, {Name: "password", Text: account.Verifier, Secret: true},
	}
}

func peerValues(c call) []control.Value {
	peer, found := c.s.peers.Lookup(firstArg(c))
	if !found {
		return nil
	}
	return valuesOfPeer(peer)
}

func valuesOfPeer(peer peers.Peer) []control.Value {
	shown := management.DirectionsOf(peer)
	filter := "check"
	if peer.SpamReportOnly {
		filter = "report"
	}
	values := []control.Value{
		{Name: "path-identity", Text: strings.Join(peer.Identities(), ","), List: true}, {Name: "spam-filter", Text: filter},
		{Name: "allowed", Text: peer.Subscription.Allowed, List: true}, {Name: "requested", Text: peer.Subscription.Requested, List: true},
		{Name: "web-logins", Text: strings.Join(shown.ManagementUsers, ","), List: true},
	}
	for _, user := range peer.ManagementUsers {
		values = append(values, control.Value{Name: "web-password:" + user.Username, Text: user.Verifier, Secret: true})
	}
	// What a direction does not have is not there, so a direction that ends says so.
	add := func(name, text string) {
		if text != "" {
			values = append(values, control.Value{Name: name, Text: text})
		}
	}
	if in := shown.Inbound; in != nil {
		add("inbound-username", in.Username)
		add("inbound-from", strings.Join(in.From, ","))
		add("inbound-paused", yesNo(in.Paused))
	}
	if peer.Inbound != nil {
		values = append(values, control.Value{Name: "inbound-password", Text: peer.Inbound.Verifier, Secret: true})
	}
	if out := shown.Outbound; out != nil {
		add("outbound-address", out.Address)
		add("outbound-username", out.Username)
		add("outbound-tls-mode", out.TLSMode)
		add("outbound-tls-ca", out.TLSCA)
		add("outbound-tls-name", out.TLSName)
		add("outbound-connections", strconv.Itoa(out.Connections))
		add("outbound-paused", yesNo(out.Paused))
	}
	if peer.Outbound != nil {
		values = append(values, control.Value{Name: "outbound-password", Text: peer.Outbound.Password, Secret: true})
	}
	return values
}

func groupValues(c call) []control.Value {
	group, found := c.s.admission.Groups().Lookup(firstArg(c))
	if !found {
		return nil
	}
	values := []control.Value{{Name: "moderated", Text: strconv.FormatBool(group.Moderated)}, {Name: "description", Text: group.Description}}
	if group.Submission != "" { // Only a moderated group has one.
		values = append(values, control.Value{Name: "submission", Text: string(group.Submission)})
	}
	return values
}

func controlKeyValues(c call) []control.Value {
	key, err := c.s.controlKeys.List().Find(firstArg(c))
	if err != nil {
		return nil
	}
	return []control.Value{{Name: "patterns", Text: key.Pattern, List: true}, {Name: "enabled", Text: yesNo(key.Enabled)}}
}

// spamRuleValues has the rules that an action names. Only spam.rule.remove takes several,
// and then each value has the name of its rule.
func spamRuleValues(c call) []control.Value {
	names := c.Args
	if c.Action != "spam.rule.remove" {
		names = names[:min(len(names), 1)]
	}
	var values []control.Value
	for _, name := range names {
		place, found := c.s.spamRules.Rules().Find(name)
		if !found {
			continue
		}
		prefix := ""
		if len(names) > 1 {
			prefix = name + "."
		}
		rule := c.s.spamRules.Rules().At(place)
		for _, value := range []control.Value{
			{Name: "field", Text: string(rule.Field)}, {Name: "pattern", Text: rule.Pattern}, {Name: "action", Text: string(rule.Action)},
			{Name: "groups", Text: rule.Groups, List: true}, {Name: "comment", Text: rule.Comment}, {Name: "until", Text: string(rule.Until)},
		} {
			value.Name = prefix + value.Name
			values = append(values, value)
		}
	}
	return values
}

// storageRuleValues has a rule as it is staged, or as it is if nothing is.
func storageRuleValues(c call) []control.Value {
	list, err := c.s.storage.ListRules()
	if err != nil {
		return nil // The action says why.
	}
	rules := list.Active.Rules
	if list.Proposed != nil {
		rules = list.Proposed.Rules
	}
	at := slices.IndexFunc(rules, func(rule storage.ListedRule) bool { return rule.Name == firstArg(c) })
	if at < 0 {
		return nil
	}
	next := ""
	if at+1 < len(rules) {
		next = rules[at+1].Name
	}
	return []control.Value{{Name: "groups", Text: rules[at].Groups, List: true}, {Name: "to", Text: rules[at].To}, {Name: "before", Text: next}}
}
