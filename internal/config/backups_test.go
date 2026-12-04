// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"strings"
	"testing"
)

func TestBackupsConfig(t *testing.T) {
	cfg, err := Parse(strings.NewReader(testKeyYAML + `
server:
  tls: {mode: none}
backups:
  schedule: "02:30"
  switches:
    remote: git@git.example.com:/srv/git/switches.git
    ssh_key: "key-data"
    known_hosts: /etc/dcdash/known_hosts
  firewalls:
    remote: ssh://git@git.example.com:2222/net/firewalls.git
    branch: backups/fw
    ssh_key: "key-data"
    known_hosts: /etc/dcdash/known_hosts
`))
	if err != nil {
		t.Fatal(err)
	}
	b := cfg.Backups
	if h, m, ok := b.ScheduleTime(); !ok || h != 2 || m != 30 {
		t.Errorf("schedule: %d %d %v", h, m, ok)
	}
	if b.Switches.Branch != "main" || b.Firewalls.Branch != "backups/fw" || b.Switches.SSHKey.Value() != "key-data" {
		t.Errorf("backups: %+v", b)
	}

	// No backups section: local repositories, no schedule.
	cfg, err = Parse(strings.NewReader(testKeyYAML + "server:\n  tls: {mode: none}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := cfg.Backups.ScheduleTime(); ok || cfg.Backups.Switches.Remote != "" || cfg.Backups.Switches.Branch != "main" {
		t.Errorf("defaults: %+v", cfg.Backups)
	}
}

func TestBackupsConfigErrors(t *testing.T) {
	_, err := Parse(strings.NewReader(testKeyYAML + `
server:
  tls: {mode: none}
backups:
  schedule: "25:00"
  switches:
    remote: https://git.example.com/net/switches.git
    branch: "../x"
  firewalls:
    ssh_key: "key-data"
`))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{
		`backups.schedule "25:00"`,
		`backups.switches.remote "https://git.example.com/net/switches.git": an SSH URL`,
		`backups.switches.branch "../x"`,
		"backups.switches.ssh_key: required with a remote",
		"backups.switches.known_hosts: required with a remote",
		"backups.firewalls: ssh_key and known_hosts need a remote",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}
