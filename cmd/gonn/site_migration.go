package main

import (
	"log/slog"

	"github.com/isotopp/gonn/internal/site"
)

// migrateSite brings site.yaml to the current format, as serve does at
// start and config set before it saves, and logs each change, one line per
// key, and where the original is.
func migrateSite(siteDir string) error {
	migration, err := site.Migrate(siteDir)
	if err != nil {
		return err
	}
	if len(migration.Changes) == 0 {
		return nil
	}
	for _, change := range migration.Changes {
		slog.Info("site.yaml migrated", "from", migration.From, "to", site.CurrentVersion, "change", change)
	}
	if migration.BackupKept {
		slog.Warn("site.yaml migrated; an older copy was there and was kept as it was, so this original is not kept", "copy", migration.Backup)
	} else {
		slog.Info("site.yaml migrated; the original is kept", "copy", migration.Backup)
	}
	return nil
}
