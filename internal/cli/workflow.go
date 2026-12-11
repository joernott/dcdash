// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/switches"
	"github.com/joernott/dcdash/internal/workflow"
)

func newWorkflowCommand(configPath *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workflow",
		Short: "Workflow utilities",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "validate [file or directory...]",
		Short: "Check workflow files (default: the directory of workflows.dir)",
		Long: "Check workflow files without a running dcdash. Without arguments, the files in the\n" +
			"directory workflows.dir of the configuration are checked. Workflows called by a\n" +
			"callActivity are looked up among the checked files; when single files are given,\n" +
			"a missing one is only a warning.",
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, onlyDirs, err := workflowPaths(*configPath, args)
			if err != nil {
				return err
			}
			defs, errs := workflow.LoadFiles(paths)
			defs, actionErrs := workflow.CheckActions(defs, actionSpecs())
			errs = append(errs, actionErrs...)
			_, callErrs := workflow.CheckCalls(defs, false)
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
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
				return fmt.Errorf("%d invalid workflow files", n)
			}
			if len(paths) == 0 {
				fmt.Fprintln(out, "no workflow files found")
			}
			return nil
		},
	})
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
	action.SortSpecs(specs)
	return specs
}

// workflowPaths returns the files to check: those of the arguments (directories are
// listed), or of workflows.dir. onlyDirs is false if a single file was given.
func workflowPaths(configPath string, args []string) (paths []string, onlyDirs bool, err error) {
	if len(args) == 0 {
		cfg, _, err := config.Load(configPath)
		if err != nil {
			return nil, false, err
		}
		args = []string{cfg.Workflows.Dir}
	}
	onlyDirs = true
	for _, a := range args {
		info, err := os.Stat(a)
		if err != nil {
			return nil, false, err
		}
		if !info.IsDir() {
			paths, onlyDirs = append(paths, a), false
			continue
		}
		files, err := workflow.Files(a)
		if err != nil {
			return nil, false, err
		}
		paths = append(paths, files...)
	}
	return paths, onlyDirs, nil
}
