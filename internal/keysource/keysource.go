// Package keysource knows the public keys that come with gonn, which sign group
// control messages, and fetches the copies that are published now.
//
// It is the only place with the addresses and with what makes a key the right
// one. The published files are not signed, so a key counts only if its
// fingerprint, algorithm and size are those in the list here. The size matters
// for a key in the format of PGP 2: anyone can make another one with the same
// fingerprint, but not of the same size.
package keysource

import (
	"slices"

	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// The addresses of the published files. The one of the ISC has the keys of a
// hundred hierarchies.
const (
	ISC  = "https://ftp.isc.org/pub/pgpcontrol/PGPKEYS"
	Dana = "https://www.dana.de/pgp/dana.txt"
)

// Key is a key that comes with gonn.
type Key struct {
	// Hierarchy is the name to show, such as "de.*".
	Hierarchy string
	// Pattern is the groups that the key is good for: those in the control.ctl
	// of INN, which excludes nothing for any of them.
	Pattern string
	// On says whether a new site has the key switched on.
	On bool
	// Fingerprint, Algorithm and Bits are what the key must have, in the form
	// of pgpcontrol.Key.
	Fingerprint string
	Algorithm   string
	Bits        int
	// UserID is a name in the key. It proves nothing, and only helps to find
	// the new key of a hierarchy that has changed it.
	UserID string
	// File is the name of the file in internal/controlkeys/keys.
	File string
	// Address is where the key is published.
	Address string
}

// The fingerprints were looked up on 2026-12-30. INN's control.ctl has the same
// for all but at.*, for which it has none. If a hierarchy changes its key, ask it
// for the new fingerprint, and enter that here.
//
// fido7.* signs its messages too, but its published key has not signed its own
// name, and GnuPG 1.4 refuses it.
var keys = []Key{
	{Hierarchy: "the Big 8", Pattern: "comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*", On: true,
		Fingerprint: "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7", Algorithm: "RSA", Bits: 4096,
		UserID: "news.announce.newgroups", File: "big8.asc", Address: ISC},
	{Hierarchy: "de.*", Pattern: "de.*", On: true,
		Fingerprint: "5BB05288BF55194F667DC2AE16262825", Algorithm: "RSA", Bits: 1024,
		UserID: "de.admin.news.announce", File: "de.asc", Address: Dana},
	{Hierarchy: "at.*", Pattern: "at.*",
		Fingerprint: "55A1EAA843E0E904FBE50572003A99CC", Algorithm: "RSA", Bits: 1024,
		UserID: "austrian usenet coordinator <control@usenet.backbone.at>", File: "at.asc", Address: ISC},
	{Hierarchy: "fr.*", Pattern: "fr.*",
		Fingerprint: "D5F369B297573622015354E7FA423E89970EB10B", Algorithm: "RSA", Bits: 4096,
		UserID: "control@usenet-fr.news.eu.org", File: "fr.asc", Address: ISC},
	{Hierarchy: "nl.*", Pattern: "nl.*",
		Fingerprint: "45200BD5A121EA7CEFB2956C25754D27", Algorithm: "RSA", Bits: 1024,
		UserID: "nl.newsgroups", File: "nl.asc", Address: ISC},
	{Hierarchy: "us.*", Pattern: "us.*",
		Fingerprint: "BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B", Algorithm: "DSA", Bits: 1024,
		UserID: "us-control@lists.killfile.org", File: "us.asc", Address: ISC},
}

// Keys returns the keys that come with gonn.
func Keys() []Key { return slices.Clone(keys) }

// Is reports whether public is this key: a copy of it, with whatever user IDs
// and signatures.
func (k Key) Is(public pgpcontrol.Key) bool {
	return public.Fingerprint == k.Fingerprint && public.Algorithm == k.Algorithm && public.Bits == k.Bits
}

// Find looks for the key among published ones. If it is not there, found is
// false. A copy that gonn cannot check with (pgpcontrol.Key.Unusable) is found
// only if there is no better one. The others are keys that claim to be of the same hierarchy: they have
// its user ID, or its fingerprint with another size. Anyone can make such a
// key, so they are for showing, never for use without a question.
func (k Key) Find(published []pgpcontrol.Key) (key pgpcontrol.Key, found bool, others []pgpcontrol.Key) {
	for _, public := range published {
		switch {
		case k.Is(public):
			if !found || key.Unusable() != nil && public.Unusable() == nil {
				key, found = public, true
			}
		case public.Fingerprint == k.Fingerprint || slices.Contains(public.UserIDs, k.UserID):
			others = append(others, public)
		}
	}
	return key, found, others
}
