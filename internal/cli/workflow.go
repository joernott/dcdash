// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/directories"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/switches"
	"github.com/joernott/dcdash/internal/workflow"
	"github.com/joernott/dcdash/internal/workflow/form"
)

func newWorkflowCommand(configPath *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workflow",
		Short: "Workflow utilities",
	}
	var formsDir string
	validate := &cobra.Command{
		Use:   "validate [file or directory...]",
		Short: "Check workflow and form files (default: the directories of the configuration)",
		Long: "Check workflow files and their forms without a running dcdash. Without arguments,\n" +
			"the files in the directories workflows.dir and workflows.forms_dir of the\n" +
			"configuration are checked. With arguments, the forms are read from --forms; without\n" +
			"it, the workflows are checked without their forms. Workflows called by a\n" +
			"callActivity are looked up among the checked files; when single files are given,\n" +
			"a missing one is only a warning.",
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, onlyDirs, configForms, configured, err := workflowPaths(*configPath, args)
			if err != nil {
				return err
			}
			if formsDir == "" {
				formsDir = configForms
			}
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			defs, errs := workflow.LoadFiles(paths)
			if formsDir != "" {
				forms, formErrs := form.Load(formsDir)
				errs = append(errs, formErrs...)
				names := slices.Sorted(maps.Keys(forms))
				for _, name := range names {
					f := forms[name]
					fmt.Fprintf(out, "%s: form %q with %d fields is valid\n", f.File, f.Name, len(f.Fields()))
				}
				var formCheckErrs, sourceErrs []error
				defs, formCheckErrs = workflow.CheckForms(defs, forms)
				defs, sourceErrs = workflow.CheckSources(defs, formSourceSpecs())
				errs = append(append(errs, formCheckErrs...), sourceErrs...)
			} else if slices.ContainsFunc(defs, usesForms) {
				fmt.Fprintln(errOut, "Warning: forms not checked; give their directory with --forms")
			}
			defs, actionErrs := workflow.CheckActions(defs, actionSpecs())
			errs = append(errs, actionErrs...)
			if configured != nil {
				var roleErrs, hookErrs []error
				defs, roleErrs = workflow.CheckRunAs(defs, configured.roles)
				defs, hookErrs = workflow.CheckWebhooks(defs, configured.webhooks)
				errs = append(append(errs, roleErrs...), hookErrs...)
			}
			_, callErrs := workflow.CheckCalls(defs, false)
			for _, err := range errs {
				fmt.Fprintln(errOut, "Error:", err)
			}
			for _, err := range callErrs {
				if onlyDirs {
					fmt.Fprintln(errOut, "Error:", err)
				} else {
					fmt.Fprintln(errOut, "Warning:", err)
				}
			}
			for _, d := range defs {
				fmt.Fprintf(out, "%s: workflow %q with %d elements is valid\n", d.File, d.Name, len(d.Elements))
			}
			if n := len(errs); n > 0 || (onlyDirs && len(callErrs) > 0) {
				if onlyDirs {
					n += len(callErrs)
				}
				return fmt.Errorf("%d invalid workflow or form files", n)
			}
			if len(paths) == 0 {
				fmt.Fprintln(out, "no workflow files found")
			}
			return nil
		},
	}
	validate.Flags().StringVar(&formsDir, "forms", "", "directory of the forms (default with arguments: none)")
	cmd.AddCommand(validate)
	return cmd
}

// actionSpecs are the actions of all modules, whether they are configured or not.
func actionSpecs() action.Specs {
	var specs action.Specs
	specs = append(specs, dns.ActionSpecs()...)
	specs = append(specs, dhcp.ActionSpecs()...)
	specs = append(specs, switches.ActionSpecs()...)
	specs = append(specs, firewalls.ActionSpecs()...)
	specs = append(specs, netbox.ActionSpecs()...)
	specs = append(specs, proxmox.ActionSpecs()...)
	specs = append(specs, directories.ActionSpecs()...)
	action.SortSpecs(specs)
	return specs
}

// workflowPaths returns the files to check: those of the arguments (directories are
// listed), or of workflows.dir with workflows.forms_dir as formsDir and the configured roles
// for run_as (nil with arguments). onlyDirs is false if a single file was given.
// configuredNames are the roles and webhooks of the configuration that workflows may name.
type configuredNames struct {
	roles, webhooks []string
}

func workflowPaths(configPath string, args []string) (paths []string, onlyDirs bool, formsDir string, configured *configuredNames, err error) {
	if len(args) == 0 {
		cfg, _, err := config.Load(configPath)
		if err != nil {
			return nil, false, "", nil, err
		}
		args, formsDir = []string{cfg.Workflows.Dir}, cfg.Workflows.FormsDir
		configured = &configuredNames{roles: []string{}, webhooks: cfg.Workflows.WebhookNames()}
		for _, r := range cfg.Roles {
			configured.roles = append(configured.roles, r.Name)
		}
	}
	onlyDirs = true
	for _, a := range args {
		info, err := os.Stat(a)
		if err != nil {
			return nil, false, "", nil, err
		}
		if !info.IsDir() {
			paths, onlyDirs = append(paths, a), false
			continue
		}
		files, err := workflow.Files(a)
		if err != nil {
			return nil, false, "", nil, err
		}
		paths = append(paths, files...)
	}
	return paths, onlyDirs, formsDir, configured, nil
}

// usesForms reports whether a workflow has a form on its start event or a user task.
func usesForms(d *workflow.Definition) bool {
	return slices.ContainsFunc(d.Elements, func(e workflow.Element) bool { return e.Form != "" })
}
