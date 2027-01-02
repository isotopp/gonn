package main

import (
	"os"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/faults"
	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
)

// The fault hooks of a gonnfaults build (internal/faults) reach the stores
// through their test seams, under the store names of the sync round. In
// any other build the hooks are nil and the options stay as they are.

func metadataWithFaults(hooks *faults.Set) metadata.Options {
	var options metadata.Options
	if sync := hooks.FileSync(admissionstate.MetadataStore); sync != nil {
		options.FileSync = sync
	}
	if connector := hooks.Connector(admissionstate.MetadataStore); connector != nil {
		options.Connector = connector
	}
	return options
}

// articlesWithFaults is for the article store, whose files package articles
// opens itself.
func articlesWithFaults(hooks *faults.Set, options articles.Options) articles.Options {
	options.Faults = articles.Faults{
		Write: hooks.StoreWrite(admissionstate.ArticlesStore),
		Sync:  hooks.StoreSync(admissionstate.ArticlesStore),
		Free:  hooks.StoreSpace(admissionstate.ArticlesStore),
	}
	return options
}

func spoolWithFaults(hooks *faults.Set, storageDir string, options spool.Options) spool.Options {
	if sync := hooks.CycbuffSync(storageDir); sync != nil {
		options.FileSync = sync
	}
	if write := hooks.CycbuffWrite(storageDir); write != nil {
		options.FileWrite = write
	}
	return options
}

// queueWithFaults is outbound's QueueOptions.
func queueWithFaults(hooks *faults.Set) func(string) peerqueue.Options {
	return func(peer string) peerqueue.Options {
		store := admissionstate.QueueStore(peer)
		options := peerqueue.Options{FileSync: hooks.FileSync(store)}
		if fault := hooks.StoreWrite(store); fault != nil {
			options.Write = func(file *os.File, p []byte) (int, error) {
				if err := fault(file.Name()); err != nil {
					return 0, err
				}
				return file.Write(p)
			}
		}
		return options
	}
}

// hashWithFaults lets the hooks count and slow the password hashes of
// logins on every service.
func hashWithFaults(hooks *faults.Set) {
	if hash := hooks.PasswordHash(); hash != nil {
		password.SetVerifyHook(hash)
	}
}

// keySourceWithFaults returns what fetches the published keys. A test can name
// another server for them.
func keySourceWithFaults(hooks *faults.Set) func() keysource.Fetcher {
	if source := hooks.KeySource(); source != nil {
		return source
	}
	return func() keysource.Fetcher { return keysource.Fetcher{} }
}
