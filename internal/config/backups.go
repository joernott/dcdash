// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"regexp"
	"strings"
	"time"
)

// Backups configures the configuration backups of switches and firewalls
// (tasks 19.3–19.6, docs/backups.md). The backups are kept in git repositories
// below <data_dir>/backups.
type Backups struct {
	// Schedule is the daily time ("HH:MM", local time) at which all switches and
	// firewalls are backed up; empty: only on request.
	Schedule string `yaml:"schedule"`
	// Switches and Firewalls configure the upstream of each repository.
	Switches  BackupRepo `yaml:"switches"`
	Firewalls BackupRepo `yaml:"firewalls"`
}

// BackupRepo configures the upstream a backup repository is pushed to.
type BackupRepo struct {
	// Remote is an SSH URL (ssh://git@host[:port]/path.git or git@host:path.git);
	// empty: the repository is only kept locally.
	Remote string `yaml:"remote"`
	// Branch is pushed to the remote; default main.
	Branch string `yaml:"branch"`
	// SSHKey is the private key (OpenSSH or PEM format), usually file:/etc/dcdash/....
	SSHKey Secret `yaml:"ssh_key"`
	// KnownHosts is a known_hosts file with the host key of the remote.
	KnownHosts string `yaml:"known_hosts"`
}

var (
	// scpRemote is git's short SSH syntax user@host:path.
	scpRemote   = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:\S+$`)
	branchName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)
	backupTimes = "15:04"
)

// ScheduleTime returns the hour and minute of the schedule; ok is false if
// there is none.
func (b Backups) ScheduleTime() (hour, minute int, ok bool) {
	t, err := time.Parse(backupTimes, b.Schedule)
	if b.Schedule == "" || err != nil {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}

func (b *Backups) applyDefaults() {
	for _, r := range []*BackupRepo{&b.Switches, &b.Firewalls} {
		if r.Branch == "" {
			r.Branch = "main"
		}
	}
}

func (b Backups) validate(add func(string, ...any)) {
	if b.Schedule != "" {
		if _, err := time.Parse(backupTimes, b.Schedule); err != nil {
			add("backups.schedule %q: a time HH:MM, for example \"02:00\"", b.Schedule)
		}
	}
	for _, x := range []struct {
		name string
		repo BackupRepo
	}{{"switches", b.Switches}, {"firewalls", b.Firewalls}} {
		r, prefix := x.repo, "backups."+x.name
		if r.Branch != "" && (!branchName.MatchString(r.Branch) || strings.Contains(r.Branch, "..")) {
			add("%s.branch %q: not a valid branch name", prefix, r.Branch)
		}
		if r.Remote == "" {
			if r.SSHKey.IsSet() || r.KnownHosts != "" {
				add("%s: ssh_key and known_hosts need a remote", prefix)
			}
			continue
		}
		if !strings.HasPrefix(r.Remote, "ssh://") && !scpRemote.MatchString(r.Remote) {
			add("%s.remote %q: an SSH URL, ssh://git@host/path.git or git@host:path.git", prefix, r.Remote)
		}
		if !r.SSHKey.IsSet() {
			add("%s.ssh_key: required with a remote", prefix)
		}
		if r.KnownHosts == "" {
			add("%s.known_hosts: required with a remote (the host key of the remote is checked)", prefix)
		}
	}
}
