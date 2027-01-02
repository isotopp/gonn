package admins

import (
	"sync/atomic"

	"github.com/isotopp/gonn/internal/password"
)

// Registry has the admin accounts in use. The zero Registry has none. It is safe
// for concurrent use and takes no lock.
type Registry struct {
	accounts atomic.Pointer[Accounts]
}

// Publish replaces the accounts. The caller must not change them afterwards.
func (r *Registry) Publish(accounts Accounts) { r.accounts.Store(&accounts) }

// Accounts returns the accounts in use, which the caller must not change.
func (r *Registry) Accounts() Accounts {
	if accounts := r.accounts.Load(); accounts != nil {
		return *accounts
	}
	return nil
}

// Identity is an account with the password it was used with. It is valid until
// the password changes or the account is disabled or removed, and does not
// become valid again, also if the account is enabled again or a new one has the
// same name and password. A change of the access leaves it valid. The zero
// Identity never is.
type Identity struct {
	name     string
	verifier string
	mark     string
}

func (a Account) identity() Identity {
	return Identity{name: a.Name, verifier: a.Verifier, mark: a.Mark}
}

// Name is the name of the account, or empty for the zero Identity.
func (i Identity) Name() string { return i.name }

// Login checks a name and a password. Each call costs one password hash, in time
// and memory, also if the account is unknown or disabled. So the caller must
// limit how many run at once, and count the failures, as weblogin.Gate does.
func (r *Registry) Login(name, secret string) (Identity, bool) {
	account, exists := r.Accounts()[name]
	if !password.CheckLogin(account.Verifier, exists && !account.Disabled, secret) {
		return Identity{}, false
	}
	// The account may have changed during the hash.
	identity := account.identity()
	if _, valid := r.Access(identity); !valid {
		return Identity{}, false
	}
	return identity, true
}

// Access returns what identity may do now, and false if it is no longer valid.
// It costs a map lookup, so a session asks on each request.
func (r *Registry) Access(identity Identity) (Access, bool) {
	account, exists := r.Accounts()[identity.name]
	if !exists || account.Disabled || account.identity() != identity {
		return "", false
	}
	return account.Access, true
}
