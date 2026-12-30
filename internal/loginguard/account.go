package loginguard

// Account is what a failed login counts for: a name with the kind of its account.
// A reader, a peer and an admin can have the same name, and they are not the same
// account. So a login of one of them must not clear the failures of another. Only
// the functions below make one, so the kind cannot be forgotten.
type Account struct{ key string }

// Reader is the account of a reader, over NNTP and in the web newsreader.
func Reader(name string) Account { return Account{"r-" + name} }

// Peer is the login of a peer, for its feed and for management.
func Peer(name string) Account { return Account{"p-" + name} }

// Admin is the account of an admin.
func Admin(name string) Account { return Account{"a-" + name} }
