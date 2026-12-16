// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/docs"
	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/backup"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/directories"
	"github.com/joernott/dcdash/internal/directories/ad"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/dns/addns"
	"github.com/joernott/dcdash/internal/dns/bind"
	"github.com/joernott/dcdash/internal/dns/cloudflare"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/help"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/ldapauth"
	"github.com/joernott/dcdash/internal/lockout"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/prefs"
	"github.com/joernott/dcdash/internal/project"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/status"
	"github.com/joernott/dcdash/internal/store"
	"github.com/joernott/dcdash/internal/switches"
	"github.com/joernott/dcdash/internal/totp"
	"github.com/joernott/dcdash/internal/vault"
	"github.com/joernott/dcdash/internal/version"
	"github.com/joernott/dcdash/internal/workflow"
)

// app holds the services of a running server and what they add to it.
type app struct {
	routes     []func(*http.ServeMux)
	middleware []func(http.Handler) http.Handler
	// runners are background tasks that run until the context is canceled.
	runners []func(context.Context) error
	closers []func() error
	// statusChecks are shown on the dashboard (GET /api/v1/status).
	statusChecks []status.Check
	// audit is the audit log, e.g. for metrics.
	audit *audit.Log
}

// Close releases resources (e.g. the syslog connection).
func (a *app) Close() {
	for _, c := range a.closers {
		_ = c()
	}
}

// newApp creates the services that need the database: audit log, sessions,
// authorization and the login API.
func newApp(ctx context.Context, cfg *config.Config, st *store.Store, log zerolog.Logger) (*app, error) {
	a := &app{}
	kr, err := newKeyring(ctx, cfg, st)
	if err != nil {
		return nil, err
	}
	proxies, err := cfg.Server.TrustedProxyPrefixes()
	if err != nil {
		return nil, err
	}

	auditLog, err := newAuditLog(cfg.Audit, st, log, a)
	if err != nil {
		return nil, err
	}
	a.audit = auditLog
	a.runners = append(a.runners, func(ctx context.Context) error { return auditLog.Run(ctx, cfg.Audit.Retention.D()) })

	roles := rbac.NewResolver(cfg.Auth.RootGroup, cfg.RBACRoles())
	authz := auth.NewAuthorizer(roles, auditLog)
	sessions := session.NewManager(st.DB(), cfg.Auth.Session.Lifetime.D(), cfg.Auth.Session.IdleTimeout.D(), log)
	a.runners = append(a.runners, sessions.Run)

	authSvc, directory, err := newAuthService(cfg.Auth, sessions, authz, auditLog, totp.NewStore(st.DB(), kr), kr, log)
	if err != nil {
		return nil, err
	}
	a.statusChecks = append(a.statusChecks, status.Check{Name: "database", Kind: "system", Check: st.Check})
	if directory != nil {
		a.statusChecks = append(a.statusChecks, status.Check{Name: "directory", Kind: "system", Detail: directory.Status})
	}
	a.routes = append(a.routes,
		authSvc.Register,
		func(mux *http.ServeMux) {
			auditLog.Register(mux, func(h http.Handler) http.Handler { return auth.Require(rbac.PermAuditRead, h) })
		},
		func(mux *http.ServeMux) { prefs.NewStore(st.DB()).Register(mux, auditLog, auth.RequireSession) },
	)
	docsSvc, err := help.New(docs.FS, version.Version)
	if err != nil {
		return nil, err
	}
	a.routes = append(a.routes, func(mux *http.ServeMux) { docsSvc.Register(mux, auth.RequireAuthenticated) })
	pve, err := newProxmox(cfg.Proxmox, auditLog, sessions, log)
	if err != nil {
		return nil, err
	}
	if pve != nil {
		a.statusChecks = append(a.statusChecks, pve.StatusChecks()...)
		a.routes = append(a.routes, pve.Register)
	}
	dnsSvc, err := newDNS(cfg.DNS, cfg.Directories, auditLog, log)
	if err != nil {
		return nil, err
	}
	if dnsSvc != nil {
		a.statusChecks = append(a.statusChecks, dnsSvc.StatusChecks()...)
		a.routes = append(a.routes, dnsSvc.Register)
	}
	var dhcpSvc *dhcp.Service
	if len(cfg.DHCP.Servers) > 0 {
		if dhcpSvc, err = dhcp.NewService(cfg.DHCP.Servers, auditLog, log); err != nil {
			return nil, err
		}
		links := map[string]*status.Links{}
		for _, s := range cfg.DHCP.Servers {
			links[s.Name] = statusLinks(s.Links)
		}
		dhcpSvc.SetLinks(links)
		a.statusChecks = append(a.statusChecks, dhcpSvc.StatusChecks()...)
		a.routes = append(a.routes, dhcpSvc.Register)
	}
	// Backups of switches and firewalls (tasks 19.3–19.6).
	var backupJobs []backup.Job
	// The keyring the backups are encrypted with (task 22.2), and the repositories by name.
	keyring, err := backup.OpenKeyring(filepath.Join(cfg.DataDir, "backups", "keyring.asc"))
	if err != nil {
		return nil, err
	}
	backupRepos := map[string]*backup.Repo{}
	var firewallSvc *firewalls.Service
	if len(cfg.Firewalls) > 0 {
		fwSvc, err := firewalls.NewService(cfg.Firewalls, auditLog, log)
		if err != nil {
			return nil, err
		}
		repo, err := backup.Open(filepath.Join(cfg.DataDir, "backups", "firewalls"), cfg.Backups.Firewalls, log)
		if err != nil {
			return nil, err
		}
		repo.SetEncryption(keyring, cfg.Backups.Firewalls.Recipients())
		backupRepos["firewalls"] = repo
		fwSvc.SetBackups(repo)
		backupJobs = append(backupJobs, fwSvc.BackupJob())
		a.statusChecks = append(a.statusChecks, fwSvc.StatusChecks()...)
		a.routes = append(a.routes, fwSvc.Register)
		firewallSvc = fwSvc
	}
	var dirSvc *directories.Service
	if len(cfg.Directories) > 0 {
		if dirSvc, err = directories.NewService(cfg.Directories, auditLog, log); err != nil {
			return nil, err
		}
		dirSvc.EnableSelfService(lockoutPolicy(cfg.Auth.Lockout.User), lockoutPolicy(cfg.Auth.Lockout.IP))
		a.statusChecks = append(a.statusChecks, dirSvc.StatusChecks()...)
		a.routes = append(a.routes, dirSvc.Register)
	}
	var switchSvc *switches.Service
	if len(cfg.Switches) > 0 {
		swSvc, err := switches.NewService(cfg.Switches, auditLog, log)
		if err != nil {
			return nil, err
		}
		repo, err := backup.Open(filepath.Join(cfg.DataDir, "backups", "switches"), cfg.Backups.Switches, log)
		if err != nil {
			return nil, err
		}
		repo.SetEncryption(keyring, cfg.Backups.Switches.Recipients())
		backupRepos["switches"] = repo
		swSvc.SetBackups(repo)
		backupJobs = append(backupJobs, swSvc.BackupJob())
		a.statusChecks = append(a.statusChecks, swSvc.StatusChecks()...)
		a.routes = append(a.routes, swSvc.Register)
		a.closers = append(a.closers, swSvc.Close)
		switchSvc = swSvc
	}
	if len(backupRepos) > 0 {
		keys, err := backup.NewKeys(keyring, cfg.Backups, backupRepos, auditLog, log)
		if err != nil {
			return nil, err
		}
		keys.WarnUnusable()
		a.routes = append(a.routes, keys.Register)
	}
	if h, m, ok := cfg.Backups.ScheduleTime(); ok && len(backupJobs) > 0 {
		daily := backup.Daily(h, m, log.With().Str("component", "backup").Logger(), backupJobs...)
		a.runners = append(a.runners, func(ctx context.Context) error { daily(ctx); return nil })
	}
	var nb *netbox.Service
	if cfg.NetBox.Enabled() {
		if nb, err = netbox.NewService(cfg.NetBox, auditLog, log); err != nil {
			return nil, err
		}
		a.statusChecks = append(a.statusChecks, nb.StatusChecks()...)
		a.routes = append(a.routes, nb.Register)
		// Changes of guests, DHCP reservations and DNS records are written to
		// NetBox (task 12.3).
		if pve != nil {
			pve.SetNetBox(nb)
		}
		if dhcpSvc != nil {
			dhcpSvc.SetNetBox(nb)
		}
		if dnsSvc != nil {
			dnsSvc.SetNetBox(nb)
		}
		if switchSvc != nil {
			switchSvc.SetNetBox(nb)
		}
		// The comparison view (task 12.4) reads the state of the modules.
		var (
			gs netbox.GuestSource
			rs netbox.ReservationSource
			ds netbox.RecordSource
		)
		if pve != nil {
			gs = pve
		}
		if dhcpSvc != nil {
			rs = dhcpSvc
		}
		if dnsSvc != nil {
			ds = dnsSvc
		}
		nb.SetSources(gs, rs, ds)
		// The device comparison (task 18.5): Proxmox nodes and switches.
		var (
			ns  netbox.NodeSource
			sws netbox.SwitchSource
		)
		if pve != nil {
			ns = pve
		}
		if switchSvc != nil {
			sws = switchSvc
		}
		nb.SetDeviceSources(ns, sws)
	}
	// Projects (tasks 12.8, 19.2): groups of objects tagged with the project name.
	projects := project.New(ctx, cfg.Projects, nb, auditLog, log)
	if nb != nil {
		nb.SetProjects(projects)
	}
	a.runners = append(a.runners, projects.Run)
	a.statusChecks = append(a.statusChecks, projects.StatusChecks()...)
	a.routes = append(a.routes, projects.Register)
	if pve != nil {
		pve.SetProjects(projects)
		projects.SetGuestSource(pve)
	}
	if dirSvc != nil {
		// Active Directory groups of projects (task 16.9).
		projects.SetGroupSource(dirSvc)
	}
	// Workflow definitions (task 24.3, ADR 0011) and the actions they can use (24.5).
	// The modules register their actions before the workflows are loaded.
	actions := action.NewRegistry()
	if dnsSvc != nil {
		actions.Register(dnsSvc.Actions()...)
	}
	if dhcpSvc != nil {
		actions.Register(dhcpSvc.Actions()...)
	}
	if switchSvc != nil {
		actions.Register(switchSvc.Actions()...)
	}
	if firewallSvc != nil {
		actions.Register(firewallSvc.Actions()...)
	}
	if nb != nil {
		actions.Register(nb.Actions()...)
	}
	if pve != nil {
		actions.Register(pve.Actions()...)
	}
	if dirSvc != nil {
		actions.Register(dirSvc.Actions()...)
	}
	// Data sources of forms (task 25.5, ADR 0012): the options of selections, with the
	// permissions of the user.
	sources := formsource.NewRegistry()
	registerFormSources(sources, formSourceDeps{dns: dnsSvc, dhcp: dhcpSvc, switches: switchSvc, firewalls: firewallSvc,
		netbox: nb, proxmox: pve, directories: dirSvc, projects: projects})
	a.routes = append(a.routes, sources.RegisterRoutes)
	roleNames := []string{}
	for _, r := range roles.Roles() {
		roleNames = append(roleNames, r.Name)
	}
	workflows := workflow.New(cfg.Workflows, actions, sources.Specs(), roleNames, log)
	a.runners = append(a.runners, workflows.Run)
	// The engine (tasks 24.6, 24.7) runs the instances as their starters, with the groups
	// they have in the directory now.
	// API tokens (task 27.3) start workflows as their role while they are valid.
	tokens := apitoken.NewStore(st.DB())
	tokenRoles := func() []string {
		return slices.DeleteFunc(slices.Clone(roleNames), func(n string) bool { return n == rbac.RootRole })
	}
	a.routes = append(a.routes, apitoken.NewAPI(tokens, tokenRoles, auditLog).Register)
	engine := workflow.NewEngine(cfg.Workflows, workflows, actions, workflow.NewDirectoryIdentity(directory, roles).WithTokens(tokens.Check),
		workflow.NewSQLStore(st.DB(), kr), auditLog, log)
	a.runners = append(a.runners, engine.Run)
	// Schedules (task 27.2) start their workflows as the role run_as.
	scheduler := workflow.NewScheduler(workflows, engine, log)
	a.runners = append(a.runners, scheduler.Run)
	// Events (task 27.5): successful audit entries start the workflows that subscribe to them.
	events := workflow.NewEvents(workflows, engine, cfg.Workflows.MaxEventDepth, log)
	auditLog.OnEntry(events.Publish)
	a.runners = append(a.runners, events.Run)
	a.routes = append(a.routes, workflow.NewAPI(workflows, engine, sources).WithScheduler(scheduler).WithTokens(tokens).
		WithWebhooks(cfg.Workflows.Webhooks).Register)
	// Workflow editor (task 28.2): checks drafts against the published schema and the loader.
	editor, err := workflow.NewEditor(workflows, docs.WorkflowSchema)
	if err != nil {
		return nil, err
	}
	a.routes = append(a.routes, editor.Register)
	a.statusChecks = append(a.statusChecks, workflows.StatusChecks()...)
	a.middleware = append(a.middleware,
		httpx.ClientIPMiddleware(proxies), sessions.Middleware, authz.Middleware,
		// API tokens for the REST API (task 29.2) replace the session of a request.
		tokens.Middleware(roles.Role, auditLog),
		session.CSRFExcept(auth.LoginPath, directories.ChangePasswordPath))
	return a, nil
}

// newAuditLog creates the audit log with the configured additional outputs.
func newAuditLog(cfg config.Audit, st *store.Store, log zerolog.Logger, a *app) (*audit.Log, error) {
	var sinks []audit.Sink
	if cfg.File != "" {
		sinks = append(sinks, audit.NewFileSink(cfg.File))
		log.Info().Str("file", cfg.File).Msg("audit log: writing to file")
	}
	if cfg.Syslog.Enabled {
		s, err := audit.NewSyslogSink(cfg.Syslog.Network, cfg.Syslog.Address, cfg.Syslog.Tag)
		if err != nil {
			return nil, fmt.Errorf("audit.syslog: %w", err)
		}
		a.closers = append(a.closers, s.Close)
		sinks = append(sinks, s)
		log.Info().Str("address", cfg.Syslog.Address).Msg("audit log: writing to syslog")
	}
	return audit.New(st.DB(), log, sinks...), nil
}

// newKeyring builds the key ring from the configuration and verifies that it
// matches the data in the store.
func newKeyring(ctx context.Context, cfg *config.Config, st *store.Store) (*vault.Keyring, error) {
	current, err := vault.ParseKey(cfg.Security.EncryptionKey.Value())
	if err != nil {
		return nil, fmt.Errorf("security.encryption_key: %w", err)
	}
	var previous [][]byte
	for _, s := range cfg.Security.PreviousEncryptionKeys {
		k, err := vault.ParseKey(s.Value())
		if err != nil {
			return nil, fmt.Errorf("security.previous_encryption_keys: %w", err)
		}
		previous = append(previous, k)
	}
	kr, err := vault.New(current, previous...)
	if err != nil {
		return nil, err
	}
	if err := kr.Verify(ctx, st, store.ErrNotFound); err != nil {
		return nil, err
	}
	return kr, nil
}

// newAuthService creates the authentication service.
func newAuthService(a config.Auth, sessions *session.Manager, authz *auth.Authorizer, auditLog *audit.Log,
	totpStore *totp.Store, kr *vault.Keyring, log zerolog.Logger,
) (*auth.Service, *ldapauth.Client, error) {
	opts := auth.Options{
		TOTP:        totpStore,
		Keyring:     kr,
		TOTPIssuer:  a.TOTP.Issuer,
		TOTPLockout: lockoutPolicy(a.Lockout.TOTP),
		Sessions:    sessions,
		Authorizer:  authz,
		Audit:       auditLog,
		UserLockout: lockoutPolicy(a.Lockout.User),
		IPLockout:   lockoutPolicy(a.Lockout.IP),
		Log:         log,
	}
	if a.Local.Enabled {
		local, err := auth.NewLocalAccount(a.Local.Username, a.Local.PasswordHash.Value())
		if err != nil {
			return nil, nil, err
		}
		opts.Local = local
		log.Warn().Str("username", a.Local.Username).Msg("break-glass account enabled (always requires TOTP)")
	}
	if a.LDAP.Enabled() {
		client, err := ldapauth.New(a.LDAP, log)
		if err != nil {
			return nil, nil, err
		}
		opts.LDAP = client
		urls := make([]string, 0, len(a.LDAP.Endpoints()))
		for _, s := range a.LDAP.Endpoints() {
			urls = append(urls, s.URL)
		}
		log.Info().Strs("urls", urls).Str("mode", a.LDAP.Mode).Msg("LDAP authentication enabled")
	} else {
		log.Warn().Msg("auth.ldap.url and auth.ldap.servers are not set: LDAP login is disabled")
	}
	client, _ := opts.LDAP.(*ldapauth.Client)
	return auth.New(opts), client, nil
}

func lockoutPolicy(p config.LockoutPolicy) lockout.Policy {
	return lockout.Policy{MaxFailures: p.MaxFailures, Window: p.Window.D(), Duration: p.Duration.D()}
}

// newProxmox creates the Proxmox module, or nil if no cluster is configured.
func newProxmox(cfg config.Proxmox, auditLog *audit.Log, sessions *session.Manager, log zerolog.Logger) (*proxmox.Service, error) {
	if len(cfg.Clusters) == 0 {
		return nil, nil
	}
	clusters := make([]*proxmox.Cluster, 0, len(cfg.Clusters))
	for _, c := range cfg.Clusters {
		cl, err := proxmox.New(c, log)
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, cl)
		log.Info().Str("cluster", c.Name).Int("endpoints", len(c.Endpoints)).Msg("proxmox: cluster configured")
	}
	return proxmox.NewService(clusters, auditLog, sessions, log), nil
}

// newDNS creates the DNS module, or nil if no provider is configured.
func newDNS(cfg config.DNS, dirs config.Directories, auditLog *audit.Log, log zerolog.Logger) (*dns.Service, error) {
	if len(cfg.Providers) == 0 {
		return nil, nil
	}
	providers := make([]dns.Provider, 0, len(cfg.Providers))
	for _, p := range cfg.Providers {
		switch p.Type {
		case config.DNSTypeCloudflare:
			providers = append(providers, cloudflare.New(p, log))
		case config.DNSTypeBind:
			var files bind.ZoneFiles
			if p.Bind.SFTP.Enabled() {
				sf, err := bind.NewSFTP(p.Bind.SFTP, p.RequestTimeout())
				if err != nil {
					return nil, fmt.Errorf("dns provider %s: %w", p.Name, err)
				}
				files = sf
			}
			bp, err := bind.New(p, files, log)
			if err != nil {
				return nil, err
			}
			providers = append(providers, bp)
		case config.DNSTypeAD:
			i := slices.IndexFunc(dirs, func(d config.Directory) bool { return d.Name == p.AD.Directory })
			if i < 0 {
				return nil, fmt.Errorf("dns provider %s: no directory %q", p.Name, p.AD.Directory)
			}
			dir, err := ad.New(dirs[i], log)
			if err != nil {
				return nil, err
			}
			providers = append(providers, addns.New(p, dir, log))
		}
		log.Info().Str("provider", p.Name).Str("type", p.Type).Msg("dns: provider configured")
	}
	svc := dns.NewService(providers, auditLog, log)
	links := map[string]*status.Links{}
	for _, p := range cfg.Providers {
		links[p.Name] = statusLinks(p.Links)
	}
	svc.SetLinks(links)
	return svc, nil
}
