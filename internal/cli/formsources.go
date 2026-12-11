// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/directories"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/project"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/switches"
)

// formSourceDeps are the modules that offer data sources for forms; nil if not configured.
type formSourceDeps struct {
	dns         *dns.Service
	dhcp        *dhcp.Service
	switches    *switches.Service
	firewalls   *firewalls.Service
	netbox      *netbox.Service
	proxmox     *proxmox.Service
	directories *directories.Service
	projects    *project.Service
}

// registerFormSources registers the data sources of the configured modules (task 25.5).
func registerFormSources(r *formsource.Registry, d formSourceDeps) {
	if d.dns != nil {
		r.Register(d.dns.FormSources()...)
	}
	if d.dhcp != nil {
		r.Register(d.dhcp.FormSources()...)
	}
	if d.switches != nil {
		r.Register(d.switches.FormSources()...)
	}
	if d.firewalls != nil {
		r.Register(d.firewalls.FormSources()...)
	}
	if d.netbox != nil {
		r.Register(d.netbox.FormSources()...)
	}
	if d.proxmox != nil {
		r.Register(d.proxmox.FormSources()...)
	}
	if d.directories != nil {
		r.Register(d.directories.FormSources()...)
	}
	if d.projects != nil {
		r.Register(d.projects.FormSources()...)
	}
}

// formSourceSpecs are the data sources of all modules, whether they are configured or not.
func formSourceSpecs() []formsource.Spec {
	var specs []formsource.Spec
	for _, s := range [][]formsource.Spec{dns.FormSourceSpecs(), dhcp.FormSourceSpecs(), switches.FormSourceSpecs(),
		firewalls.FormSourceSpecs(), netbox.FormSourceSpecs(), proxmox.FormSourceSpecs(), directories.FormSourceSpecs(),
		project.FormSourceSpecs()} {
		specs = append(specs, s...)
	}
	formsource.SortSpecs(specs)
	return specs
}
