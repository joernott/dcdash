// SPDX-License-Identifier: GPL-3.0-or-later

package switches

import (
	"context"
	"slices"

	"github.com/joernott/dcdash/internal/backup"
)

// Backups of the running configurations (task 19.4, docs/backups.md).

// AuditBackup is the audit action of a backup; AuditBackup+".download" the one of
// a download.
const AuditBackup = Module + ".backup"

// SetBackups connects the backup repository of the switches. Called before
// Register.
func (s *Service) SetBackups(repo *backup.Repo) {
	s.backups = &backup.Source{Module: Module, Kind: "switch", Ext: ".cfg", ContentType: "text/plain; charset=utf-8",
		Names: func() []string { return slices.Clone(s.order) },
		Fetch: func(ctx context.Context, name string) ([]byte, error) {
			return s.switches[name].backend.RunningConfig(ctx)
		},
		WriteError: s.writeError, Repo: repo, Audit: s.audit, Log: s.log}
}

// BackupJob backs up all switches (task 19.6); nil without SetBackups.
func (s *Service) BackupJob() backup.Job {
	if s.backups == nil {
		return nil
	}
	return s.backups.Job()
}
