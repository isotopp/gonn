package admission_test

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/counters"
)

// Without strict-cancels, anybody can withdraw an article that has no lock. With
// it, nobody can. An article with a lock goes with its key in both cases, and only so.
func TestStrictCancels(t *testing.T) {
	const key = "a2V5"
	hash := sha256.Sum256([]byte(key))
	lock := "Cancel-Lock: sha256:" + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n"
	for _, strict := range []bool{false, true} {
		s := newJunkSite(t, junkRules, func(o *admission.Options) { o.Articles.StrictCancels = strict })
		for _, request := range []struct{ name, header, filed string }{
			{"cancel", "Control: cancel ", "control.cancel"}, {"supersedes", "Supersedes: ", transferGroup},
		} {
			for _, test := range []struct {
				name, lock, key string
				gone            bool
			}{
				{"unlocked", "", "", !strict},
				{"unlocked-with-key", "", "Cancel-Key: sha256:" + key + "\r\n", !strict},
				{"locked", lock, "", false},
				{"locked-with-key", lock, "Cancel-Key: sha256:" + key + "\r\n", true},
			} {
				target, id := "<"+request.name+"-"+test.name+"@x.example>", "<by-"+request.name+"-"+test.name+"@x.example>"
				s.send(transferGroup, target, test.lock, counters.TransferAccepted, transferGroup)
				s.send(transferGroup, id, request.header+target+"\r\n"+test.key, counters.TransferAccepted, request.filed)
				if gone := s.filedIn(target) == nil; gone != test.gone {
					t.Errorf("strict %t, %s of %s: gone is %t; want %t", strict, request.name, test.name, gone, test.gone)
				}
			}
		}
	}
}
