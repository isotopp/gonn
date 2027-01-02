package loginguard_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
)

// A reader, a peer and an admin of one name are three accounts. Whoever has the
// password of one gets nothing for guessing at another.
func TestAccountsOfOneNameCountApart(t *testing.T) {
	accounts := map[string]loginguard.Account{"reader": loginguard.Reader("kris"), "peer": loginguard.Peer("kris"), "admin": loginguard.Admin("kris")}
	a := addr("192.0.2.1")
	for victim, guessed := range accounts {
		for own, known := range accounts {
			if own == victim {
				continue
			}
			t.Run(victim+" guessed by "+own, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := loginguard.New(loginguard.DefaultOptions(), nil, nil)
					guesses := 0
					for began := time.Now(); time.Since(began) < time.Hour; {
						if delay, locked := c.Check(a, known); !locked {
							time.Sleep(delay)
							c.Succeed(a, known)
						}
						delay, locked := c.Check(a, guessed)
						if locked {
							time.Sleep(time.Minute)
							continue
						}
						time.Sleep(delay + hashTime)
						c.Fail(a, guessed)
						guesses++
					}
					if guesses > 150 {
						t.Errorf("%d guesses in an hour", guesses)
					}
				})
			})
		}
	}
}
