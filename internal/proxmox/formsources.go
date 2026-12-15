// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that Proxmox offers (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "proxmox.clusters", Description: "Proxmox clusters"},
		{Name: "proxmox.nodes", Params: []string{"cluster"}, Description: "Nodes of a cluster"},
		{Name: "proxmox.templates", Params: []string{"cluster"},
			Description: "VM templates of a cluster (value: VM ID); with provisioning only those that may be cloned"},
		{Name: "proxmox.storages", Params: []string{"cluster", "node"},
			Description: "Storages of a node; with provisioning the allowed ones for disks"},
		{Name: "proxmox.bridges", Params: []string{"cluster", "node"},
			Description: "Network bridges and SDN VNets of a node; with provisioning only the allowed ones"},
		{Name: "proxmox.isos", Params: []string{"cluster", "node"},
			Description: "ISO images on the image storages of a node (value: volume); only with provisioning"},
		{Name: "proxmox.ostemplates", Params: []string{"cluster", "node"},
			Description: "Container templates on the image storages of a node (value: volume); only with provisioning"},
		{Name: "proxmox.vmids", Params: []string{"cluster"},
			Description: "The ranges of VM IDs of new guests (value: min-max, e.g. 1000-1999); only with provisioning"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "proxmox.clusters", s.sourceClusters),
		formsource.Bind(specs, "proxmox.nodes", s.sourceNodes),
		formsource.Bind(specs, "proxmox.templates", s.sourceTemplates),
		formsource.Bind(specs, "proxmox.storages", s.sourceStorages),
		formsource.Bind(specs, "proxmox.bridges", s.sourceBridges),
		formsource.Bind(specs, "proxmox.vmids", s.sourceVMIDs),
		formsource.Bind(specs, "proxmox.isos", func(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
			return s.sourceVolumes(ctx, subj, params, "iso")
		}),
		formsource.Bind(specs, "proxmox.ostemplates", func(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
			return s.sourceVolumes(ctx, subj, params, "vztmpl")
		}),
	}
}

func (s *Service) sourceClusters(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			out = append(out, formsource.Option{Value: n, Label: n})
		}
	}
	return out, nil
}

// sourceResources returns the resources of the cluster in params that the subject may read;
// keep selects them. An unknown or invisible cluster gives no options.
func (s *Service) sourceResources(ctx context.Context, subj *rbac.Subject, params map[string]string,
	keep func(c *Cluster, x Resource) (string, bool)) ([]formsource.Option, error) {
	c, err := s.actionCluster(subj, params["cluster"])
	if err != nil {
		return nil, nil //nolint:nilerr // an unknown cluster has no options
	}
	res, err := c.Resources(ctx)
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, x := range res {
		perm, ok := keep(c, x)
		if ok && subj.Can(rbac.P(Module, c.Name(), perm, rbac.ActionRead)) {
			out = append(out, resourceOption(x))
		}
	}
	slices.SortFunc(out, func(a, b formsource.Option) int { return cmp.Compare(a.Label, b.Label) })
	return out, nil
}

func resourceOption(x Resource) formsource.Option {
	switch x.Type {
	case "node":
		return formsource.Option{Value: x.Node, Label: x.Node}
	case "storage":
		return formsource.Option{Value: x.Storage, Label: x.Storage}
	default:
		label := strconv.Itoa(x.VMID)
		if x.Name != "" {
			label = fmt.Sprintf("%s (%d)", x.Name, x.VMID)
		}
		return formsource.Option{Value: x.VMID, Label: label}
	}
}

func (s *Service) sourceNodes(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	return s.sourceResources(ctx, subj, params, func(_ *Cluster, x Resource) (string, bool) {
		return nodeResource(x.Node), x.Type == "node"
	})
}

func (s *Service) sourceTemplates(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	return s.sourceResources(ctx, subj, params, func(c *Cluster, x Resource) (string, bool) {
		p, on := c.Provisioning()
		ok := x.Type == TypeQEMU && x.Template != 0 && (!on || len(p.Templates) == 0 || p.Templates.Contains(x.VMID))
		return guestResource(TypeQEMU, x.VMID), ok
	})
}

// sourceStorages returns the storages of a node; with provisioning, the active ones of
// provisioning.storages that hold disks, like the creation wizard offered them.
func (s *Service) sourceStorages(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	node := params["node"]
	c, err := s.actionCluster(subj, params["cluster"])
	if err == nil {
		if p, on := c.Provisioning(); on {
			if !nodeNamePattern.MatchString(node) || !subj.Can(rbac.P(Module, c.Name(), nodeResource(node), rbac.ActionRead)) {
				return nil, nil
			}
			all, err := c.NodeStorages(ctx, node, "")
			if err != nil {
				return nil, err
			}
			var out []formsource.Option
			for _, st := range all {
				content := strings.Split(st.Content, ",")
				if st.Active != 0 && slices.Contains(p.Storages, st.Storage) &&
					(slices.Contains(content, "images") || slices.Contains(content, "rootdir")) {
					out = append(out, formsource.Option{Value: st.Storage, Label: st.Storage})
				}
			}
			return out, nil
		}
	}
	return s.sourceResources(ctx, subj, params, func(_ *Cluster, x Resource) (string, bool) {
		return "storage/" + x.Node + "/" + x.Storage, x.Type == "storage" && x.Node == node
	})
}

func (s *Service) sourceBridges(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	c, err := s.actionCluster(subj, params["cluster"])
	node := params["node"]
	if err != nil || !nodeNamePattern.MatchString(node) || !subj.Can(rbac.P(Module, c.Name(), nodeResource(node), rbac.ActionRead)) {
		return nil, nil //nolint:nilerr // an unknown cluster or node has no options
	}
	bridges, err := c.Bridges(ctx, node)
	if err != nil {
		return nil, err
	}
	p, on := c.Provisioning()
	var out []formsource.Option
	for _, b := range bridges {
		if !on || slices.Contains(p.Bridges, b.Name) {
			out = append(out, formsource.Option{Value: b.Name, Label: b.Name})
		}
	}
	return out, nil
}

// sourceVolumes returns the volumes of a content type (iso or vztmpl) on the image storages
// of the node in params, if the cluster has provisioning settings.
func (s *Service) sourceVolumes(ctx context.Context, subj *rbac.Subject, params map[string]string, kind string) ([]formsource.Option, error) {
	c, err := s.actionCluster(subj, params["cluster"])
	node := params["node"]
	if err != nil || !nodeNamePattern.MatchString(node) || !subj.Can(rbac.P(Module, c.Name(), nodeResource(node), rbac.ActionRead)) {
		return nil, nil //nolint:nilerr // an unknown cluster or node has no options
	}
	p, on := c.Provisioning()
	if !on {
		return nil, nil
	}
	storages, err := c.NodeStorages(ctx, node, "")
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, st := range storages {
		if st.Active == 0 || !slices.Contains(p.ImageStorages, st.Storage) || !slices.Contains(strings.Split(st.Content, ","), kind) {
			continue
		}
		vols, err := c.StorageContent(ctx, node, st.Storage, kind)
		if err != nil {
			return nil, err
		}
		for _, v := range vols {
			out = append(out, formsource.Option{Value: v.VolID, Label: v.VolID})
		}
	}
	slices.SortFunc(out, func(a, b formsource.Option) int { return cmp.Compare(a.Label, b.Label) })
	return out, nil
}

// sourceVMIDs offers the ranges of VM IDs that new guests of the cluster may have, as
// "min-max"; the rule vmid of forms checks an ID against them (task 28.8.7). Without a
// range in the configuration every ID from 100 is allowed.
func (s *Service) sourceVMIDs(_ context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	c, err := s.actionCluster(subj, params["cluster"])
	if err != nil {
		return nil, nil //nolint:nilerr // an unknown cluster has no options
	}
	p, on := c.Provisioning()
	if !on {
		return nil, nil
	}
	ranges := p.VMIDs.Strings()
	if len(ranges) == 0 {
		ranges = []string{"100-999999999"}
	}
	out := make([]formsource.Option, 0, len(ranges))
	for _, r := range ranges {
		out = append(out, formsource.Option{Value: r, Label: r})
	}
	return out, nil
}
