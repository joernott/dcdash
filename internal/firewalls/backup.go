// SPDX-License-Identifier: GPL-3.0-or-later

package firewalls

import (
	"context"
	"slices"

	"github.com/joernott/dcdash/internal/backup"
)

// Backups of the configurations, config.xml (task 19.5, docs/backups.md).

// AuditBackup is the audit action of a backup; AuditBackup+".download" the one of
// a download.
const AuditBackup = Module + ".backup"

// SetBackups connects the backup repository of the firewalls. Called before
// Register.
func (s *Service) SetBackups(repo *backup.Repo) {
	s.backups = &backup.Source{Module: Module, Kind: "firewall", Ext: ".xml", ContentType: "application/xml",
		Names: func() []string { return slices.Clone(s.order) },
		Fetch: func(ctx context.Context, name string) ([]byte, error) {
			return s.firewalls[name].backend.ConfigBackup(ctx)
		},
		WriteError: s.writeError, Repo: repo, Audit: s.audit, Log: s.log}
}

// BackupJob backs up all firewalls (task 19.6); nil without SetBackups.
func (s *Service) BackupJob() backup.Job {
	if s.backups == nil {
		return nil
	}
	return s.backups.Job()
}
