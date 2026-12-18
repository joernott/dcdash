// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/rbac"
)

// newTokenCommand manages the API tokens that start workflows (task 27.3) and use the REST
// API (task 29.1).
func newTokenCommand(configPath *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "token",
		Short: "Manage API tokens for the REST API and for starting workflows",
		Long: "Manage the API tokens that use the REST API (--api) or start workflows with\n" +
			"POST /api/v1/workflows/{name}/start (--workflow), with the permissions of their role.\n" +
			"Run these commands as the user dcdash runs as (e.g. sudo -u dcdash dcdash token ...).",
	}
	var (
		role      string
		workflows []string
		apiAccess bool
		days      int
	)
	create := &cobra.Command{
		Use:   "create NAME",
		Short: "Create a token; its secret is shown once",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openState(cmd.Context(), *configPath)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			roles := []string{}
			for _, r := range s.cfg.Roles {
				if r.Name != rbac.RootRole {
					roles = append(roles, r.Name)
				}
			}
			n := apitoken.New{Name: args[0], Role: role, Workflows: workflows, API: apiAccess, Lifetime: time.Duration(days) * 24 * time.Hour,
				CreatedBy: cliActor()}
			if err := n.Validate(roles); err != nil {
				return err
			}
			t, secret, err := apitoken.NewStore(s.st.DB()).Create(cmd.Context(), n)
			if err != nil {
				return err
			}
			s.record(cmd.Context(), apitoken.AuditCreate, t.Name, audit.ResultSuccess,
				map[string]any{"id": t.ID, "role": t.Role, "workflows": t.Workflows, "api": t.API, "expires": t.Expires.Format(time.RFC3339)})
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Created the API token %s (role %s, expires %s). Its secret is shown only now:\n\n%s\n",
				t.Name, t.Role, t.Expires.Format("2006-01-02"), secret)
			return nil
		},
	}
	create.Flags().StringVar(&role, "role", "", "the role whose permissions the token has (required)")
	create.Flags().StringSliceVar(&workflows, "workflow", nil,
		"a workflow the token may start with POST /api/v1/workflows/{name}/start (repeat)")
	create.Flags().BoolVar(&apiAccess, "api", false, "allow every request under /api/v1 with the permissions of the role")
	create.Flags().IntVar(&days, "days", int(apitoken.DefaultLifetime.Hours()/24), "lifetime in days (at most 366)")

	list := &cobra.Command{
		Use:   "list",
		Short: "List the tokens",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := openState(cmd.Context(), *configPath)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			l, err := apitoken.NewStore(s.st.DB()).List(cmd.Context())
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tROLE\tAPI\tWORKFLOWS\tEXPIRES\tLAST USED\tSTATE")
			now := time.Now()
			for _, t := range l {
				state := "valid"
				switch {
				case !t.Revoked.IsZero():
					state = "revoked"
				case !t.Valid(now):
					state = "expired"
				}
				used := "never"
				if !t.LastUsed.IsZero() {
					used = t.LastUsed.Local().Format("2006-01-02 15:04")
				}
				api := "no"
				if t.API {
					api = "yes"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, t.Role, api, strings.Join(t.Workflows, ","),
					t.Expires.Local().Format("2006-01-02"), used, state)
			}
			return tw.Flush()
		},
	}

	revoke := &cobra.Command{
		Use:   "revoke ID|NAME",
		Short: "Revoke a token; its running instances stop at their next action",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openState(cmd.Context(), *configPath)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			t, err := apitoken.NewStore(s.st.DB()).Revoke(cmd.Context(), args[0])
			if errors.Is(err, apitoken.ErrNotFound) {
				return fmt.Errorf("no API token %q", args[0])
			}
			if err != nil {
				return err
			}
			s.record(cmd.Context(), apitoken.AuditRevoke, t.Name, audit.ResultSuccess, map[string]any{"id": t.ID})
			fmt.Fprintf(cmd.OutOrStdout(), "Revoked the API token %s.\n", t.Name)
			return nil
		},
	}
	cmd.AddCommand(create, list, revoke)
	return cmd
}
