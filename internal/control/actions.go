package control

import (
	"maps"
	"slices"
)

// Action is what gonn has to know about a control action besides how to carry it
// out.
type Action struct {
	Effect Effect
	// Long is set for an action that may outlast the control deadline: storage
	// allocation (which group.junk.enable and spam.drop do too), retained-record
	// scans, the check of all of metadata.sqlite and the article store, a list of
	// spam hits and a try of a rule, which read articles, expiry, a mail check,
	// which mail.timeout limits, and a refresh of the keys, which fetches them.
	Long bool
	// Result is set if the journal gets what the action says when it is done, for one
	// that people run to see what comes of it.
	Result bool
	// Args are the arguments by position, for an action that is entered in the
	// journal.
	Args []Arg
	// Repeats is set if the last argument may come more than once.
	Repeats bool
	// Options are the names that may follow Args, each with a value.
	Options []string
	// Carries is set if the arguments have another action and its arguments, as Carried
	// reads them. The journal describes that one.
	Carries bool
}

// Effect says what an action does to the site. The zero value says nothing, and no
// action may have it.
type Effect int

const (
	// Reads is for an action that leaves the site as it is.
	Reads Effect = iota + 1
	// Changes is for an action that is entered in the journal.
	Changes
	// Checks is for an action that leaves the site as it is, but whose end is
	// entered in the journal too: somebody wants to know when it last went well.
	Checks
)

// Arg is an argument of an action.
type Arg struct {
	// Name is what the journal calls it.
	Name string
	Kind Kind
	// Optional is set if the argument may be missing. If several may, the last
	// ones are missing first.
	Optional bool
}

// Kind says what the journal shows of an argument.
type Kind int

const (
	// Shown is shown with its name.
	Shown Kind = iota
	// ShownIfSet is left out if it is empty.
	ShownIfSet
	// Setting is the value of the setting that the first argument names. It is
	// shown, but not if that name sounds like a secret, or is no setting, or if the
	// value has a login in it.
	Setting
	// Thing is what the action is about.
	Thing
	// FlaggedThing is a thing, and after a blank something about it.
	FlaggedThing
	// NamedValue is a name and a value with = between them.
	NamedValue
	// Lines is the input of group apply. The journal has the number of changes,
	// and the groups as things.
	Lines
	// KeyFile is a key in base64. The journal has its fingerprint as the thing.
	KeyFile
	// Size is a long text, of which only the size is shown.
	Size
	// Unshown says nothing about the change, and is left out.
	Unshown
	// Secret is never shown, and neither is an error that quotes it.
	Secret
)

var (
	patterns     = Arg{Name: "patterns"}
	username     = Arg{Name: "username"}
	password     = Arg{Name: "password", Kind: Secret}
	pathIdentity = "path-identity"
)

func thing(name string) Arg { return Arg{Name: name, Kind: Thing} }

// changes is an action whose arguments all have to be there.
func changes(args ...Arg) Action { return Action{Effect: Changes, Args: args} }

func (a Action) long() Action    { a.Long = true; return a }
func (a Action) repeats() Action { a.Repeats = true; return a }
func (a Action) result() Action  { a.Result = true; return a }

func (a Action) options(names ...string) Action { a.Options = names; return a }

func optional(arg Arg) Arg { arg.Optional = true; return arg }

var reads = Action{Effect: Reads}

// actions has every control action. The daemon refuses any other.
var actions = map[string]Action{
	"stats":  reads,
	"reload": changes(),

	"admin.log":     reads,
	"admin.list":    reads,
	"admin.add":     changes(thing("admin"), Arg{Name: "access"}, password),
	"admin.rotate":  changes(thing("admin"), password),
	"admin.access":  changes(thing("admin"), Arg{Name: "access"}),
	"admin.enable":  changes(thing("admin")),
	"admin.disable": changes(thing("admin")),
	"admin.remove":  changes(thing("admin")),

	"config.show":    reads,
	"config.sources": reads,
	"config.set":     changes(thing("setting"), Arg{Name: "value", Kind: Setting}),

	"group.list":     reads,
	"group.find":     reads,
	"group.show":     reads,
	"group.try":      reads,
	"group.add":      changes(thing("group"), Arg{Name: "moderated"}, optional(Arg{Name: "description", Kind: ShownIfSet}), optional(Arg{Name: "submission"})),
	"group.moderate": changes(thing("group"), Arg{Name: "moderated"}, optional(Arg{Name: "submission"})),
	"group.describe": changes(thing("group"), Arg{Name: "description"}),
	"group.remove":   changes(thing("group")),
	// It says what group.remove does, for the question before it.
	"group.remove.plan": reads,
	"group.apply":       changes(Arg{Name: "changes", Kind: Lines}),

	"group.junk.plan":    reads,
	"group.junk.list":    reads,
	"group.junk.enable":  changes(optional(Arg{Name: "size"})).long(),
	"group.junk.disable": changes(),
	"group.junk.add":     changes(thing("pattern")).repeats(),
	"group.junk.remove":  changes(thing("pattern")).repeats(),

	"group.unknown.list": reads,
	"group.unknown.show": reads,
	"group.unknown.like": reads,
	// The first argument is the choice that the operator was shown.
	"group.unknown.create":      changes(Arg{Name: "shown", Kind: Unshown}, Arg{Name: "group", Kind: FlaggedThing}).repeats(),
	"group.unknown.create-like": changes(Arg{Name: "shown", Kind: Unshown}, thing("group")),
	"group.unknown.junk":        changes(Arg{Name: "what"}, thing("group")).repeats(),

	"controlmsg.list": reads,
	"controlmsg.show": reads,
	"controlmsg.find": reads,
	// It prints a script, whose commands then make the changes.
	"controlmsg.checkgroups": reads,
	// The two commands of that script in one. The numbers are those of the changes that
	// were chosen, and the last arguments what was shown and which ones. The action names
	// the groups itself, since the choice may have only those that stay as they are.
	"controlmsg.compare": reads,
	"controlmsg.apply-checkgroups": changes(thing("message-id"), Arg{Name: "add"}, Arg{Name: "remove"}, Arg{Name: "moderate"}, Arg{Name: "describe"},
		Arg{Name: "left-out"}, Arg{Name: "shown", Kind: Unshown}, Arg{Name: "choice", Kind: Unshown}),
	"controlmsg.approve": changes(thing("message-id")),
	"controlmsg.applied": changes(thing("message-id")),
	"controlmsg.ignore":  changes(thing("message-id")),
	"controlmsg.forget":  changes(thing("scope")).repeats(),

	"controlkey.list": reads,
	"controlkey.look": reads,
	// The last argument stands for the key and patterns that the operator was shown.
	"controlkey.import":   changes(Arg{Name: "key", Kind: KeyFile}, patterns, optional(Arg{Name: "shown", Kind: Unshown})),
	"controlkey.pattern":  changes(thing("key"), patterns),
	"controlkey.enable":   changes(thing("key")),
	"controlkey.disable":  changes(thing("key")),
	"controlkey.remove":   changes(thing("key")),
	"controlkey.defaults": changes(),
	// It goes to the network, and names the keys that it changed itself.
	"controlkey.refresh": changes().long(),

	"peer.list":   reads,
	"peer.status": reads,
	"peer.pause":  changes(thing("peer"), optional(Arg{Name: "direction"})),
	"peer.resume": changes(thing("peer"), optional(Arg{Name: "direction"})),
	"peer.spam":   changes(thing("peer"), Arg{Name: "spam-filter"}),
	"peer.purge":  changes(thing("peer")),
	"peer.remove": changes(thing("peer")),
	// Without a username and password, or an address, the peer keeps those it has.
	"peer.inbound.set":     changes(thing("peer"), Arg{Name: "username", Kind: ShownIfSet}, password).options(pathIdentity),
	"peer.inbound.remove":  changes(thing("peer")),
	"peer.outbound.remove": changes(thing("peer")),
	"peer.outbound.set": changes(thing("peer"), Arg{Name: "address", Kind: ShownIfSet}, Arg{Name: "username", Kind: ShownIfSet}, password).
		options(pathIdentity, "tls-mode", "tls-ca", "tls-name", "connections", "paused"),
	"peer.legacy.inbound.set":     changes(thing("peer")).options("from", pathIdentity),
	"peer.legacy.outbound.set":    changes(thing("peer")).options("address", "connections", pathIdentity, "paused"),
	"peer.legacy.inbound.remove":  changes(thing("peer")),
	"peer.legacy.outbound.remove": changes(thing("peer")),
	"peer.user.list":              reads,
	"peer.user.add":               changes(thing("peer"), username, password),
	"peer.user.rotate":            changes(thing("peer"), username, password),
	"peer.user.remove":            changes(thing("peer"), username),
	"peer.subscription.show":      reads,
	"peer.subscription.limit":     changes(thing("peer"), patterns),
	"peer.subscription.request":   changes(thing("peer"), patterns),

	"spam.status": reads,
	"spam.list":   {Effect: Reads, Long: true},
	"spam.show":   reads,
	"spam.test":   reads,
	// These two are spam.list and spam.show for the browser.
	"spam.find":      {Effect: Reads, Long: true},
	"spam.view":      reads,
	"spam.rule.list": reads,
	"spam.rule.try":  {Effect: Reads, Long: true},
	// It has no command. The web asks while somebody types a rule.
	"spam.rule.check": reads,
	"spam.drop.plan":  reads,
	// The web asks for these two. gonn config show and gonn spam status have the settings.
	"spam.settings": reads,
	"spam.limit":    reads,
	// It makes a buffer for the copies, and then carries out the action in its arguments.
	// What was agreed to comes first: the bytes of the buffer, 0 for none, or any.
	"spam.drop":        {Effect: Changes, Long: true, Carries: true, Args: []Arg{{Name: "agreed"}, {Name: "action"}, optional(Arg{Name: "argument", Kind: Unshown})}, Repeats: true},
	"spam.rule.add":    changes(thing("rule"), optional(Arg{Name: "change", Kind: NamedValue})).repeats(),
	"spam.rule.set":    changes(thing("rule"), optional(Arg{Name: "change", Kind: NamedValue})).repeats(),
	"spam.rule.remove": changes(thing("rule")).repeats(),

	"user.list":      reads,
	"user.add":       changes(thing("reader"), Arg{Name: "groups"}, optional(Arg{Name: "moderates"}), password),
	"user.rotate":    changes(thing("reader"), password),
	"user.groups":    changes(thing("reader"), Arg{Name: "groups"}),
	"user.moderates": changes(thing("reader"), Arg{Name: "moderates"}),
	// An empty limit stays as it is.
	"user.limit":   changes(thing("reader"), Arg{Name: "posts", Kind: ShownIfSet}, Arg{Name: "moderated-posts", Kind: ShownIfSet}),
	"user.enable":  changes(thing("reader")),
	"user.disable": changes(thing("reader")),
	"user.remove":  changes(thing("reader")),

	"moderators.show":    reads,
	"moderators.address": reads,
	"moderators.set":     changes(Arg{Name: "list", Kind: Size}),
	"moderators.clear":   changes(),
	"motd.show":          reads,
	"motd.set":           changes(Arg{Name: "message", Kind: Size}),
	"motd.clear":         changes(),
	"mail.check":         {Effect: Checks, Long: true, Args: []Arg{optional(Arg{Name: "to"})}},

	"search.status":  reads,
	"search.rebuild": changes(),

	"operator.expire": changes().long().result(),
	"storage.check":   {Effect: Checks, Long: true, Result: true},
	// The plan says what a sync does, for the question before it. The argument stands for the
	// plan that the operator was shown.
	"storage.sync.plan":         reads,
	"storage.sync":              changes(optional(Arg{Name: "shown", Kind: Unshown})).long(),
	"storage.discard":           changes(optional(Arg{Name: "shown", Kind: Unshown})),
	"storage.buffer.list":       {Effect: Reads, Long: true},
	"storage.buffer.add":        changes(thing("buffer"), Arg{Name: "size"}, Arg{Name: "metabuf", Kind: ShownIfSet}),
	"storage.buffer.retire":     changes(thing("buffer")),
	"storage.buffer.drain":      changes(thing("buffer")).long(),
	"storage.buffer.remove":     changes(thing("buffer")).long(),
	"storage.buffer.autoremove": changes(thing("buffer")).long(),
	"storage.buffer.cleanup":    changes().long(),
	"storage.metabuf.add":       changes(thing("metabuf")),
	"storage.metabuf.remove":    changes(thing("metabuf")),
	"storage.rule.list":         reads,
	"storage.rule.set":          changes(thing("rule"), Arg{Name: "groups"}, Arg{Name: "to"}, Arg{Name: "before", Kind: ShownIfSet}),
	"storage.rule.remove":       changes(thing("rule")),
}

// ActionOf returns the action called name, and false if there is none.
func ActionOf(name string) (Action, bool) {
	action, found := actions[name]
	return action, found
}

// ActionNames lists all control actions, sorted.
func ActionNames() []string { return slices.Sorted(maps.Keys(actions)) }

// LongAction reports whether a control action may outlast the control deadline.
func LongAction(name string) bool { return actions[name].Long }
