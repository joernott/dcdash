# Implementation Plan — dcdash

Based on [concept.md](concept.md) and the decisions in [concept-review.md](concept-review.md).

## Workflow

- **Sprints and branches.** Each sprint is developed on its own branch
  `sprint/NN-<topic>`, forked from `main`. When the sprint is complete, the branch is
  **squash-merged** into `main`, and the next sprint branch is forked from the updated
  `main`. Sprint branches are kept as documentation and are never deleted.
- **Commits.** Each task gets one or more commits. Commit messages start with the task
  number, for example `2.3: Add ACME renewal loop`.
- **Numbering.** Tasks are numbered `<sprint>.<task>`. If a task turns out to need extra
  work, the plan gets a subtask `<sprint>.<task>.<n>` (for example `1.1.1`) and is amended in
  the same branch.
- **Progress.** Completed tasks are checked (`[x]`). A sprint is complete when all its tasks
  and subtasks are checked.
- **Prompts.** Every prompt is recorded in [zz_prompts.md](zz_prompts.md).

## Definition of done

These apply to every task:

- Go code is linted and covered by tests. API changes are reflected in `api/openapi.yaml`.
- Every user-visible text is translated into **English and German**. Translation keys are
  complete, and CI checks this.
- Every UI element works and is readable in **light and dark mode**.
- State-changing actions are checked for permission and written to the audit log.

## Overview

| Sprint | Branch | Goal | Release | Status |
|---|---|---|---|---|
| 0 | `sprint/00-planning` | Concept review, plan, conventions | – | done |
| 1 | `sprint/01-foundation` | Repo skeleton, config, HTTP server, frontend scaffold, CI | v0.1.0 | done |
| 2 | `sprint/02-tls` | Certificates: static files, ACME (Let's Encrypt, step-ca) | v0.1.0 | done |
| 3 | `sprint/03-auth` | State store, LDAP login, sessions, break-glass account | v0.1.0 | done |
| 4 | `sprint/04-mfa-rbac` | TOTP per role, roles and permissions, audit log, user preferences | v0.1.0 | done |
| 5 | `sprint/05-ui-shell` | Frontend shell: i18n (en/de), dark mode, login, layout, admin views | v0.1.0 | done |
| 6 | `sprint/06-proxmox` | Proxmox: inventory, power actions, console | v0.1.0 | done |
| 7 | `sprint/07-dns` | DNS: Cloudflare and bind9, zones and records | v0.1.0 | done |
| 8 | `sprint/08-dhcp` | DHCP: Kea v3 DHCPv4 and DHCPv6 | v0.1.0 | done |
| 9 | `sprint/09-release` | Hardening, documentation, packaging, **v0.1.0** | v0.1.0 | done |
| 10 | `sprint/10-proxmox-provisioning` | Creating and deleting VMs and containers, **v0.1.1** | v0.1.1 | done |
| 11 | `sprint/11-vm-config-and-ui` | LDAP failover, VM configuration, built-in documentation, layout fixes, **v0.1.2** | v0.1.2 | done |
| 12 | `sprint/12-netbox` | NetBox as common data source with write-back, projects | v0.2.0 | done |
| 13 | `sprint/13-aruba-cx` | Aruba CX 6x00 switches: VLANs, ports, MAC search | v0.2.0 | done |
| 14 | `sprint/14-opnsense` | OPNsense firewalls: health, VPN, aliases, rules, **v0.2.0** | v0.2.0 | done |
| 15 | `sprint/15-overview-links` | Overview: compact colored tiles with UI, SSH and RDP links; icons on buttons; permission reference | v0.2.1 | done |
| 16 | `sprint/16-active-directory` | Active Directory and Samba: users, groups, AD DNS, self-service password change, project groups | v0.3.0 | done |
| 17 | `sprint/17-config-directory` | Configuration directory with merged files; directories in the example configuration | v0.4.0 | done |
| 18 | `sprint/18-page-layout` | Common page layout: filters and refresh in the top line, all servers on one page, closable messages, colored tables, navigation order | v0.5.0 | done |
| 19 | `sprint/19-netbox-token` | NetBox token permissions; project tags without prefix; switch and firewall backups in git | v0.6.0 | done |
| 20 | `sprint/20-backups-snapshots` | Guest page in tabs; Proxmox snapshots; backups with Proxmox Backup Server: create, restore, delete, browse and download files; library updates | v0.7.0 | done |
| 21 | `sprint/21-switch-ui-console` | Switch overview spacing; unsaved configuration indicator; text input for the Proxmox console; NetBox VMID lookup check; templates on the NetBox page; switch dependency tree | v0.8.0 | done |
| 22 | `sprint/22-switch-tree-graph` | Switch dependency tree as a graph; encrypted backups; switch overview layout | v0.9.0 | done |
| 23 | `sprint/23-bind-key-files` | BIND key files for TSIG; key material as secrets; graph display modes, full screen and PNG | v0.10.0 | done |
| 24 | `sprint/24-workflow-engine` | Workflow engine: BPMN subset in YAML/JSON, action registry, persistent instances | v0.11.0 | done |
| 25 | `sprint/25-workflow-forms` | Forms with Vueform as user tasks, data sources, open tasks | v0.11.0 | done |
| 26 | `sprint/26-workflow-migration` | UI slots for workflow buttons, guest creation as a shipped workflow, diagram view | v0.11.0 | done |
| 27 | `sprint/27-workflow-triggers` | Workflow triggers: schedules, API tokens and webhooks, dcdash events | v0.11.0 | done |
| 28 | `sprint/28-workflow-editors` | Workflow and form editors (code and graph side by side), manual tests, **v0.11.0** | v0.11.0 | done |
| 29 | `sprint/29-api-tokens` | API tokens for the whole REST API; DNS record filters, DHCP boot options and subnet options for the Foreman proxy plugins | v0.12.0 | done |
| 30 | `sprint/30-http-boot` | UEFI HTTP boot for the Foreman proxy plugins: the boot file as DHCP option 67, **v0.12.1** | v0.12.1 | in progress |

---

## Sprint 0 — Planning

- [x] **0.1** Create the prompt log `docs/zz_prompts.md`
- [x] **0.2** Review the concept (`docs/concept-review.md`)
- [x] **0.3** Create the implementation plan (this document)
- [x] **0.4** Add `CLAUDE.md` with the project conventions and workflow rules
- [x] **0.5** Resolve the open questions Q1–Q8 from the concept review and amend the plan
  if needed
  - [x] **0.5.1** Incorporate the review feedback: VM and container creation moved to
    v0.1.1 (new Sprint 10), zerolog for logging
  - [x] **0.5.2** Add the new requirements to the plan: German translation, dark mode,
    Proxmox console, DNS zone management, TOTP per role
  - [x] **0.5.3** Decide how bind9 zone files are provisioned: SFTP, because dcdash can't be
    assumed to run on the BIND primary

## Sprint 1 — Foundation

- [x] **1.1** Repository layout: Go module, `cmd/dcdash`, `internal/...`, `web/`, `docs/`,
  `LICENSE` (GPLv3), SPDX headers, `.editorconfig`, `.gitignore`
- [x] **1.2** Build tooling: Makefile or Taskfile (build, test, lint, dev), pinned Go and
  Node versions
  - [x] **1.2.1** Development VM: pinned toolchain versions (`.go-version`,
    `.node-version`, `.golangci-lint-version`) and the provisioning script
    `scripts/setup-dev-vm.sh` for Debian 13 (Go, Node.js, golangci-lint, Docker). Needed
    because the Windows workstation can't run the toolchain
- [x] **1.3** CLI skeleton: `serve`, `version`, `config validate`
- [x] **1.4** Configuration: YAML schema and loader with defaults and validation, secret
  references (`env:NAME`, `file:/path`), permission warning for world-readable files, example
  `config.example.yaml`
- [x] **1.5** Logging with `rs/zerolog`: JSON or console output, configurable level, request
  ID in log context
- [x] **1.6** HTTP server: router, middleware (request ID, logging, panic recovery, security
  headers), graceful shutdown, `/healthz`, `/readyz`, `/api/v1/version`
- [x] **1.7** Frontend scaffold: Vue 3, TypeScript, Vite, Tailwind CSS v4 (class-based dark
  variant), Pinia, Vue Router, vue-i18n (en and de), ESLint and Prettier, Vitest
- [x] **1.8** Embed the frontend build with `go:embed`, SPA fallback routing, dev proxy setup
  (Vite → Go backend)
- [x] **1.9** OpenAPI 3 spec skeleton (`api/openapi.yaml`) and a TypeScript client
  generated from it
- [x] **1.10** CI with GitHub Actions: Go lint and test, frontend lint, test and build,
  translation key completeness check, combined binary build
- [x] **1.11** Developer documentation: `docs/development.md`

## Sprint 2 — TLS and Certificates

- [x] **2.1** Certificate manager interface with hot reload through
  `tls.Config.GetCertificate`
- [x] **2.2** Provider for static files: load the PEM cert, chain and key, and reload when
  the files change
- [x] **2.3** ACME provider (lego): account registration and storage, configurable
  directory URL, additional trusted root CA (for step-ca)
- [x] **2.4** DNS-01 solvers: Cloudflare (API token) and RFC 2136 (bind9 with TSIG)
- [x] **2.5** Renewal loop: renew before expiry, retry with backoff, log events, expose
  certificate expiry in `/readyz` (the metric follows with the metrics endpoint in 9.2)
- [x] **2.6** HTTP→HTTPS redirect listener, TLS 1.2 minimum, secure cipher defaults, HSTS
- [x] **2.7** Integration tests against Pebble, and against step-ca where possible
- [x] **2.8** Documentation: certificate configuration for all three modes

## Sprint 3 — State Store and Authentication

- [x] **3.1** State store: SQLite (`modernc.org/sqlite`), migrations, data directory from
  the config
- [x] **3.2** Encryption of secrets at rest: AES-GCM, key from the config or a key file,
  key rotation concept documented
- [x] **3.3** LDAP client: LDAPS and StartTLS, custom CA, service bind, user search and
  bind, connection timeouts
- [x] **3.4** Group resolution: AD nested groups (matching rule in chain) and generic LDAP
  (`memberOf` or group search), groups given as CN or DN
- [x] **3.5** Sessions: server-side store, opaque cookie, absolute lifetime and idle
  timeout from the config, logout, cleanup job
- [x] **3.6** CSRF protection for state-changing requests
- [x] **3.7** Login rate limiting and temporary lockout per user and per source IP
  - [x] **3.7.1** Client IP behind reverse proxies: `server.trusted_proxies`; `X-Forwarded-For`
    is only used when the request comes from a trusted proxy (otherwise all clients would
    share the proxy address and the per-IP lockout would lock everyone out)
- [x] **3.8** API: `POST /auth/login`, `POST /auth/logout`, `GET /auth/me`
- [x] **3.9** LDAP integration tests:
  - AD mode against the existing Samba AD server in the network, with connection data and
    test accounts from environment variables. The tests are skipped when these aren't set
    (for example in GitHub Actions, which can't reach the internal network).
  - Generic LDAP mode against an OpenLDAP container, which also runs in CI.
- [x] **3.10** Break-glass local account: disabled by default, password hash in the config,
  always holds `root` and always requires TOTP, every use is audited and logged as a warning

## Sprint 4 — TOTP, Authorization, Audit and Preferences

- [x] **4.1** Two-step login: password first, then TOTP when required, with a session that
  only becomes fully authenticated after the second step
  - [x] **4.1.1** Sessions that wait for the TOTP step or the enrollment expire after
    10 minutes
- [x] **4.2** TOTP requirement per role (`require_totp`, default `true`): required if any of
  the user's roles requires it; always required for `root` and the break-glass account;
  enforced once a user has enrolled voluntarily
  - [x] **4.2.1** Integration test against the Samba AD: a member of `dashroot` enrolls TOTP,
    gets the root role and logs in again with the TOTP step
- [x] **4.3** TOTP enrollment: generate the secret and QR code, confirm with one code, store
  it encrypted
  - [x] **4.3.1** `dcdash totp enroll`: the break-glass account enrolls on the server only, so
    that its password alone never grants access
  - [x] **4.3.2** `dcdash reencrypt`: re-encrypt stored secrets after a key rotation (promised in
    `docs/security.md`)
- [x] **4.4** Recovery codes: generate them, store them hashed, single use
- [x] **4.5** TOTP replay protection and lockout after repeated failures
- [x] **4.6** Role model: built-in `root` (group `dashroot`), roles from the config with
  group mappings, `require_totp` and permission strings
- [x] **4.7** Permission engine: the `module:instance:resource:action` grammar, wildcards,
  action hierarchy (`read` < `operate` < `console` < `write` < `admin`), unit tests
- [x] **4.8** Authorization middleware and helpers for API handlers, permissions exposed in
  `/auth/me`
- [x] **4.9** Audit log: data model, writer, logging of logins and every state change,
  query API with filters, optional output to syslog or a file
  - [x] **4.9.1** Test that `configs/config.example.yaml` stays valid (it had no test yet)
- [x] **4.10** Admin API: list and terminate sessions, reset a user's TOTP (root only), plus
  the `dcdash totp reset` CLI command
- [x] **4.11** User preferences: storage and API (`GET`/`PUT /api/v1/me/preferences`) for
  language and theme

## Sprint 5 — Frontend Shell

- [x] **5.1** Design system: Tailwind theme tokens for light and dark, base components
  (button, table, form, modal, toast), each checked in both themes
- [x] **5.2** Dark mode: light, dark and system modes (`prefers-color-scheme`), toggle in the
  user menu, stored in the user preferences, inline bootstrap script so the page doesn't
  flash the wrong theme on load
- [x] **5.3** i18n: vue-i18n setup, English and German message files, browser language
  detection, language switcher stored in the user preferences, localized date and number
  formats
- [x] **5.4** API client layer: error handling (localized messages), CSRF header,
  session-expiry handling
  - [x] **5.4.1** Vite dev server over HTTPS with the dev certificate: the session cookie is
    always `Secure` (`__Host-` prefix), so it is not sent over plain HTTP (added in 3.5)
- [x] **5.5** Login page with the TOTP step
- [x] **5.6** TOTP enrollment page: QR code (rendered in the browser from the `otpauth://` URI
  returned by the API, see 4.3), confirmation, recovery code display; voluntary enrollment and
  new recovery codes from the user menu
- [x] **5.7** App layout: navigation that only shows modules the user may use, user menu
  (theme, language, logout)
- [x] **5.8** Route guards based on permissions
- [x] **5.9** Home dashboard: per-backend health tiles
  - [x] **5.9.1** `GET /api/v1/status` for logged-in users: database, certificate and directory
    (later the backends), checked concurrently; `/readyz` stays limited to what a load balancer
    needs, so a directory outage does not take dcdash and the break-glass access offline
- [x] **5.10** Admin views: audit log (filter, paginate), sessions, TOTP reset
- [x] **5.11** Frontend tests (Vitest) and an end-to-end smoke test (Playwright) for login,
  run in both themes and both languages

## Sprint 6 — Proxmox

- [x] **6.1** Configuration: several clusters, each with several endpoints, API token, CA
  or fingerprint, and optional console credentials (see 6.6)
- [x] **6.2** Client wrapper around `go-proxmox`: endpoint failover, timeouts, health check.
  Changed: dcdash uses its own small client instead of go-proxmox, see
  `docs/adr/0002-proxmox-client.md`
- [x] **6.3** Read API: clusters, nodes with resource usage, VMs and containers with status
  and details
- [x] **6.4** Operate API: start, shutdown, stop, reboot, suspend, resume, all checked for
  permission and audited
- [x] **6.5** Task tracking: task status and log, polling the result of an action
- [x] **6.6** Console spike: find out whether the Proxmox `vncwebsocket` and `termproxy`
  accept API-token authentication; otherwise use a dedicated Proxmox user with tickets.
  Record the decision in `docs/adr/`
- [x] **6.7** Console backend: websocket proxy for `vncproxy` (VMs) and `termproxy`
  (containers, node shell), short-lived one-time console tickets, `console` permission,
  audit of console session start and end
  - [x] **6.7.1** Terminals (containers, node shells) use the console user, because Proxmox
    rejects the termproxy login with API tokens (ADR 0001); VNC uses the API token. The
    cluster list reports `terminals`, the API answers 409 `terminal_unavailable` without a
    console user
- [x] **6.8** Frontend inventory: cluster overview, node list, VM and container list with
  filter and search, detail view, action buttons with confirmation
- [x] **6.9** Frontend console: noVNC for VMs, xterm.js for containers and node shells,
  full-screen mode and theming for dark mode
  - [x] **6.9.1** Fix: the noVNC canvas had no height. The Proxmox fake speaks a minimal RFB
    server, so the end-to-end test checks the VNC console
  - [x] **6.9.2** The guest page shows the live status (`status/current`), because the
    cluster resource list lags about 10 seconds behind
- [x] **6.10** Tests: HTTP and websocket mocks of the Proxmox API; manual test against a
  real cluster documented

## Sprint 7 — DNS (Cloudflare and bind9)

- [x] **7.1** `dns.Provider` interface (zones and records) and a common record model (A,
  AAAA, CNAME, MX, TXT, SRV, PTR, NS, CAA) with validation
- [x] **7.2** Cloudflare provider (`cloudflare-go`): list, create and delete zones (account
  ID), record CRUD, `proxied`, TTL, comments
- [x] **7.3** bind9 provider, read: AXFR with TSIG
- [x] **7.4** bind9 provider, write: RFC 2136 updates with TSIG, prerequisite checks to
  avoid lost updates
- [x] **7.5** bind9 server operations through `rndc` (status, reload, `addzone`,
  `delzone`), using a configured key file and binary path
- [x] **7.6** bind9 zone file provisioning over SFTP (`x/crypto/ssh`, `pkg/sftp`):
  - Per-primary configuration: host, port, user, private key file, pinned host key or
    `known_hosts`, remote zone directory
  - Atomic upload (temporary file, then rename), and removal of the zone file and `.jnl`
  - Zone file rendering from the SOA/NS template in the config
  - Connection health check
- [x] **7.7** bind9 zone creation and deletion: create the zone file, `rndc addzone`,
  catalog zone update; and the reverse for deletion, with a safety confirmation
- [x] **7.8** DNS API for zones and records (per-instance permissions, audited)
- [x] **7.9** Frontend: zone list with create and delete, record table with filter, create,
  edit and delete dialogs, provider-specific fields
- [x] **7.10** Tests: bind9 containers (primary with an SFTP server, and a secondary with a
  catalog zone) for integration tests, HTTP mocks for Cloudflare
- [x] **7.11** Documentation:
  - Required `named.conf` settings: TSIG key, `update-policy`, `allow-transfer`,
    `allow-new-zones`, catalog zone, rndc
  - SFTP user setup on the primary: chrooted, SFTP only, dedicated key, directory
    permissions shared with `named`
  - Cloudflare token permissions

## Sprint 8 — DHCP (Kea v3)

- [x] **8.1** Kea 3.x API research: control socket configuration, authentication, hooks
  needed (`lease_cmds`, `host_cmds` with a host database, `stat_cmds`, and `subnet_cmds` if
  useful); amend this sprint if needed
  (`docs/adr/0003-kea-api.md`)
- [x] **8.2** Kea client: HTTP and HTTPS, basic auth, client certificates, command and
  response model, error mapping
- [x] **8.3** Capability detection with `list-commands`, `status-get` and `version-get`
- [x] **8.4** Read API: subnets and pools with utilisation, leases for v4 and v6 (search by
  IP, MAC or DUID, hostname)
  - [x] **8.4.1** Reservations from the configuration file and the host database
    (`operation-target`), the configuration ones read-only
- [x] **8.5** Write API: delete a lease, host reservation CRUD (`host_cmds`), all checked
  for permission and audited
- [x] **8.6** HA pair awareness in the config: grouping and choosing the write target
  - [x] **8.6.1** Check with an HA pair in containers whether lease changes through
    `lease_cmds` reach the partner; otherwise delete leases on both partners
- [x] **8.7** Frontend: server overview, subnet utilisation, lease search, reservation
  management, features hidden when the server doesn't support them
- [x] **8.8** Tests: Kea 3.x container (DHCPv4 and DHCPv6, with hooks and a host database)
  for integration tests
  - [x] **8.8.1** PostgreSQL image with the Kea schema from the source archive, pinned by
    SHA-256
- [x] **8.9** Documentation: Kea prerequisites (control sockets, hooks, host database)

## Sprint 9 — Hardening and Release v0.1.0

- [x] **9.1** Security review: authentication flows, session handling, CSRF, headers,
  websocket proxy, input validation, secret handling, dependency audit (`govulncheck`,
  `npm audit`)
  - [x] **9.1.1** Strict DNS names: zone and record names allow only letters, digits, `_` and
    `-` per label (`*` as leftmost record label). miekg/dns accepted tabs, `;`, braces and `#`, which
    a zone admin could use to inject options into `rndc addzone` or other record types into updates
  - [x] **9.1.2** Login and TOTP lockout count attempts in progress (parallel requests got past
    the limit), IPv6 clients per /64, a hard cap on tracked keys; user names over 256 characters
    or with control characters are rejected before logging
  - [x] **9.1.3** Sessions and consoles: an open console no longer extends the idle timeout, at
    most 3 consoles in preparation per session, a TOTP reset ends the user's sessions; read and
    idle timeouts for the HTTP server
  - [x] **9.1.4** Warning for `file:` secrets readable by other users; DNS updates record the
    previous values in the audit log; review results and known limitations in `security.md`
- [x] **9.2** Optional Prometheus `/metrics` endpoint, including certificate expiry
- [x] **9.3** End-to-end test suite against the full docker compose environment
- [x] **9.4** UI review: German translation reviewed by a native speaker, dark and light mode
  checked for WCAG AA contrast on all views
  - [x] **9.4.1** Automated WCAG 2.1 AA check (axe-core, including color contrast) of every view
    in the end-to-end tests, in light and dark mode: no violations
- [x] **9.5** Documentation: installation, full configuration reference, admin guide, user
  guide, backend prerequisites (Proxmox token, bind, Kea, LDAP)
- [x] **9.6** Packaging: goreleaser, Linux amd64 and arm64 binaries, `.deb`/`.rpm` with a
  systemd unit, container image
- [x] **9.7** Release workflow in CI: build artifacts and checksums when a tag is pushed
- [x] **9.8** `CHANGELOG.md`, update the README, tag `v0.1.0`
- [x] **9.9** Translatable status details: `/api/v1/status` returns a detail code with parameters
  (for example the certificate expiry) instead of English text, so that the overview shows
  them in German as well (found in the 5.11 screenshots)

## Sprint 10 — Proxmox Provisioning and Release v0.1.1

- [x] **10.1** API research: `qemu` create and clone, `lxc` create, cloud-init parameters,
  storage and network options; amend this sprint if needed (results and decisions:
  [ADR 0004](adr/0004-proxmox-provisioning.md))
- [x] **10.2** Configuration: provisioning defaults and limits per cluster (allowed
  storages, bridges and VLANs, templates, maximum CPU, memory and disk)
- [x] **10.3** Create VMs: clone from a template (full or linked), and create from an ISO
- [x] **10.4** Cloud-init for VMs: user, SSH keys, IP configuration, DNS settings
- [x] **10.5** Create containers from templates: resources, network, root password or SSH
  keys
- [x] **10.6** Delete VMs and containers: the user types the name to confirm, the action is
  audited, and an optional purge removes them from backup jobs and HA
- [x] **10.7** Free VM and container ID allocation, and progress tracking with the task API
  - [x] **10.7.1** Provisioning jobs: the backend runs the steps of a creation (clone, wait,
    configure, grow the disk, start) and the browser polls the job
- [x] **10.8** Frontend: creation wizard for VMs and containers, and the delete dialog
- [x] **10.9** Tests: mocked API, manual test against a real cluster documented
  - [x] **10.9.1** Fixes from the test on a real cluster: the guest name is read from the
    configuration (the inventory lags behind after a creation), all storages of a node are
    listed, the token commands in `proxmox.md` work in bash
- [x] **10.10** Documentation, `CHANGELOG.md`, tag `v0.1.1`

## Sprint 11 — LDAP Failover, VM Configuration, UI Fixes and Release v0.1.2

- [x] **11.1** LDAP failover: `auth.ldap` accepts several URLs, which are tried in order
  until one answers (connection or TLS errors move on to the next one, wrong credentials do
  not). TLS settings, including a fingerprint per URL, the status check and the
  documentation are adapted
- [x] **11.2** Built-in documentation: a "Documentation" menu in the top bar shows the
  documentation from `docs/` (embedded in the binary, in the language of the user where
  available; currently English only), with working links between the pages
- [x] **11.3** Wider layout: the content uses more of wide screens (for example 1920 pixels)
  instead of a narrow centered column
- [x] **11.4** Proxmox guest list: the "Actions" column gets about 20% more width, so that
  all buttons fit in one line in English and German; the German label "Arbeitsspeicher"
  in the "Usage" column becomes "RAM"
- [x] **11.5** DNS zone view: the "Edit" and "Delete" buttons fit into the "Actions" column
  in English and German
- [x] **11.6** DHCP view: remove the status box of the DHCP server and move the server
  selection below the "DHCP" heading
- [x] **11.7** Sessions: find out why users are logged out after a few minutes of
  inactivity, fix it, and keep sessions alive for 8 hours (adjust the default of
  `auth.session.idle_timeout` if needed)
- [x] **11.8** API research for the VM configuration: changing options, disks and network
  devices of VMs (`PUT/POST .../config`, `resize`, `unlink`, pending changes, hot-plug,
  required privileges); amend this sprint if needed (results and decisions:
  [ADR 0005](adr/0005-proxmox-vm-configuration.md))
- [x] **11.9** Change VM options on the guest page, for example `agent`, `boot`, `onboot`,
  CPU and memory, with pending changes (they apply after a restart) shown as such
- [x] **11.10** VM disks: create, attach, detach, resize and delete disks, limited to the
  storages and limits of the provisioning configuration
- [x] **11.11** VM network devices: add, edit and remove, limited to the allowed bridges and
  VLANs
- [x] **11.12** Tests (mocked API, manual test against a real cluster) and documentation
  - [x] **11.12.1** Hardware changes against a real cluster; fix: a stale digest is reported
    by Proxmox as "checksum mismatch"
- [x] **11.13** Creation wizard: several network devices on the "Network and login" step (VMs
  and containers), each limited to the allowed bridges and VLANs, with its own IP
  configuration
- [x] **11.14** Creation wizard: steps after "Network and login" for DHCP reservations (IPv4
  and IPv6, per network device) and DNS records (A, AAAA and optionally PTR). The MAC
  addresses are fixed before the creation so that reservations can be made. The steps are
  shown only with the matching DHCP and DNS permissions; the creation job adds the entries
  and reports each one
- [x] **11.15** `CHANGELOG.md`, tag `v0.1.2`

## Sprint 12 — NetBox

- [x] **12.1** API research: NetBox REST API (devices, virtual machines, interfaces, IP
  addresses, prefixes, VLANs, MAC addresses), token permissions, and the mapping between
  dcdash objects and NetBox objects; results in an ADR, amend this sprint if needed
  ([ADR 0006](adr/0006-netbox.md))
- [x] **12.2** Configuration and client; NetBox as a common data source, for example VLAN
  names, prefixes and free IP addresses in the creation wizard
  - [x] **12.2.1** `netbox` configuration section, client (tokens v1 and v2, TLS, errors),
    status on the overview page
  - [x] **12.2.2** Fake NetBox (`test/nbfake`) with the calls of ADR 0006
  - [x] **12.2.3** VLAN names and free addresses in the creation wizard
- [x] **12.3** Write-back: changes in dcdash update NetBox (creating, changing and deleting
  guests, disks and network devices; DHCP reservations; DNS names). A failed NetBox update
  does not undo the change itself, but it is shown to the user and written to the audit log
  - [x] **12.3.1** Creating and deleting guests (job step)
  - [x] **12.3.2** Changing options, disks and network devices of VMs
  - [x] **12.3.3** DHCP reservations and DNS `A`/`AAAA` records
  - [x] **12.3.4** Web interface: NetBox results and errors after changes
- [x] **12.4** Comparison view: differences between NetBox and the actual state of the
  connected systems
- [x] **12.5** Permissions and audit actions, navigation entry
- [x] **12.6** Tests: fake NetBox server, manual test against a real NetBox documented
- [x] **12.7** Documentation
- [x] **12.8** Projects: tags `project-<name>` group the objects of a project. Projects are
  defined in YAML files in `/etc/dcdash/projects` (one file per project: tag name, color;
  more metadata later); dcdash synchronizes their tags to NetBox
  - [x] **12.8.1** Design: project files, tag synchronization, which objects carry project
    tags in NetBox and Proxmox, permissions ([ADR 0007](adr/0007-projects.md))
  - [x] **12.8.2** `projects` configuration, loading and reloading the project files, tag
    synchronization to NetBox, status on the overview page
  - [x] **12.8.3** Assigning projects: creation wizard and guest page (NetBox VM, its
    addresses and Proxmox tags), DHCP reservations and DNS records (their NetBox addresses);
    VLANs, prefixes, IP addresses and ranges, and switch ports (device interfaces) in NetBox
  - [x] **12.8.4** Project pages: a list of all projects and a page per project with all
    related objects and links to them in dcdash
  - [x] **12.8.5** Permissions and audit, tests, OpenAPI, documentation

## Sprint 13 — Aruba CX 6x00 Switches

- [x] **13.1** API research: AOS-CX REST API (sessions, VLANs, interfaces, MAC address
  table, LLDP, saving the configuration); results in an ADR, amend this sprint if needed
- [x] **13.2** Configuration and client for several switches, inventory and health status
- [x] **13.3** Port overview across all switches: status, speed, VLANs, PoE, LLDP neighbor
  - [x] **13.3.1** Compact overview of all switches like their front panels (odd ports above,
    even ports below, SFP ports at the end), with https and ssh links
- [x] **13.4** Find devices by MAC address across all switches, telling access ports from
  uplinks
- [x] **13.5** Manage VLANs: create, rename and delete, on one or several switches
- [x] **13.6** Configure ports: enable and disable, description, access VLAN, trunk VLANs;
  the change is saved to the startup configuration
- [x] **13.7** NetBox write-back for switch VLANs and ports (see 12.3); projects for switch ports on
  the switch pages (see 12.8)
  - [x] **13.7.1** Test with the NetBox copy: device DCDASH-SW33; shared NetBox VLANs are only
    renamed or deleted if dcdash created them
- [x] **13.8** Permissions and audit actions, navigation entry
- [x] **13.9** Tests: fake AOS-CX server, manual test against a real switch documented
- [x] **13.10** Documentation
- [x] **13.11** NetBox test with a copy of the production database (see 12.3): keep interfaces
  maintained by hand, matched by name or MAC address, and delete only interfaces dcdash
  created

## Sprint 14 — OPNsense Firewalls and Release v0.2.0

- [x] **14.1** API research: OPNsense API (system status, gateways, services, WireGuard,
  IPsec, aliases, filter rules with savepoint and rollback); results in an ADR, amend this
  sprint if needed
- [x] **14.2** Configuration and client, health check (system, gateways, services) on the
  overview page
- [x] **14.3** VPN status: WireGuard peers (last handshake, traffic) and IPsec tunnels
  (phase 1 and phase 2)
- [x] **14.4** Enable and disable WireGuard peers, restart IPsec tunnels
- [x] **14.5** Manage aliases
- [x] **14.6** Manage filter rules, applied with a savepoint so that a rule that cuts off
  access is rolled back automatically
- [x] **14.7** Permissions and audit actions, navigation entry
- [x] **14.8** Tests: fake OPNsense server, manual test against a real firewall documented
  - [x] **14.8.1** Test against a firewall with OPNsense 26.7 (ADR 0009, "Verification"):
    list IPsec connections without a session, map the interface names of automatic rules,
    detect missing savepoints and show the rules read-only
  - [x] **14.8.2** Rule changes on OPNsense 26.7, to which the firewalls are updated: lockout
    guard instead of the savepoint rollback, tested against the test firewall (replaces the
    planned test of savepoints on 26.1 or Business Edition 26.4)
- [x] **14.9** Documentation, `CHANGELOG.md`, tag `v0.2.0`

## Sprint 15 — Overview, Colors, Icons and Release v0.2.1

- [x] **15.1** Overview page: narrower tiles, six next to each other on wide screens instead
  of three (fewer on smaller screens); name, status and details must stay readable at that
  width
- [x] **15.2** Configuration: optional settings `ui`, `ssh` and `rdp` for everything that
  produces a tile on the overview page: Proxmox clusters, DNS servers, DHCP servers, NetBox,
  switches, firewalls and the LDAP servers (user directory). `ui` is an `https://` (or
  `http://`) URL, `ssh` and `rdp` a host with an optional port (and user for `ssh`);
  validation and documentation
- [x] **15.3** API: the status checks return the configured links; OpenAPI
- [x] **15.4** Tiles: a small button for each set (non-empty) link, left of the status
  element, like the https and ssh links of the switch overview; `ssh://` and an RDP link (the
  form that Windows and the common RDP clients open is decided in this task); en/de labels,
  light and dark mode, accessibility
- [x] **15.5** Tests and documentation for 15.1 to 15.4 (`configuration.md`, user guide)
- [x] **15.6** Colors per system on the overview page instead of the group headings:
  name and border in the system's color, background a transparent tint of it (10 % in light,
  15 % in dark mode); dcdash's own tiles keep their colors. Base colors Kea DHCP `#008037`,
  bind9 `#0066CC`, Cloudflare `#F48120`, NetBox `#00857D`, Proxmox `#D302D4`, switches
  `#90E5E6`, OPNsense `#E34A21`. As text they need 4.5:1 on the tinted background, so they
  are adjusted per mode (agreed 2026-11-23, light / dark): Kea `#007B35` / `#00A446`, bind9 `#0066CC` /
  `#148AFF`, Cloudflare `#AB5308` / `#F48120`, NetBox `#00766F` / `#009F95`, Proxmox `#B502B6` /
  `#F102F2`, switches `#1C7D7E` / `#90E5E6`, OPNsense `#BE3B18` / `#E6603C`. Color is not the only cue
  (the system type stays readable on the tile and as accessible name); a test checks the
  contrast of all colors in both modes
- [x] **15.7** DNS zones: rows highlighted in the Cloudflare or bind9 color
- [x] **15.8** All resources embedded in the binary: the UI loads nothing from elsewhere
  (fonts, icons, scripts, styles); a build check fails on external URLs in the built UI
- [x] **15.9** Icons instead of text on buttons, from Font Awesome Free, bundled as SVG
  (license CC BY 4.0 for the icons, MIT for the code; named in the third-party notices). An
  icon button with the former text as accessible name and tooltip (en/de), light and dark mode:
  - Proxmox overview and VM detail page: start `power-off` in green, shut down `power-off` in
    red, reboot `arrow-rotate-left`, suspend `moon` (regular), stop `bolt-lightning`, console
    `display`
  - Everywhere: delete `trash-can` (regular), refresh `arrows-rotate`, search
    `magnifying-glass`
  - Console page: Ctrl+Alt+Del as an own icon like Proxmox's (two small squares centered in
    the lower half, one in the upper half slightly to the right, like the keys on a keyboard)
- [x] **15.10** Icons on the DNS zone page (refresh, add record `plus`, edit `pencil`, delete)
  and the DHCP page (show leases `bookmark`)
- [x] **15.11** Icons on the firewall page: restart like the VMs' reboot, enable and disable
  with the power icon, create rules and aliases with `plus`, edit `pencil`, delete
  `trash-can`. Text buttons stay for "Update NetBox" and "Compare" on the NetBox page and for
  "Apply" and "Reset" in the audit log
- [x] **15.12** Documentation: complete list of the permissions that roles can contain (all
  modules, resources and actions, with examples); a test checks it against the permissions
  the code checks
- [x] **15.14** `.github/dependabot.yml`: updates for the Go modules, the npm packages in
  `web/`, the GitHub Actions and the base images of `packaging/Dockerfile`
- [x] **15.13** `CHANGELOG.md`
- [x] **15.15** Overview: a check that fails with an HTTP 4xx response (Kea control agents
  answer 408 now and then) is repeated once after `status.retry_delay` (default 1 s) before
  the tile shows the result

## Sprint 16 — Active Directory and Samba

Two scenarios: a Windows domain with a Windows Server 2019 domain controller in the airgapped
network, and two current Samba AD domain controllers in the test labs.

- [x] **16.1** API research, results in an ADR (amend this sprint if needed). Compare per
  feature and scenario:
  - **Agentless:** LDAPS for users, groups and passwords (`unicodePwd`, which needs an
    encrypted connection), DNS records with RFC 2136 updates signed with GSS-TSIG
    (Kerberos), DNS zones as `dnsZone` objects in the `DomainDnsZones` partition, or the
    DNS RPC protocol (MS-DNSP) that `samba-tool dns` uses; kpasswd for expired passwords.
    Works the same for Windows and Samba and needs nothing on the domain controllers.
  - **Agent on the Samba DC:** a small dcdash agent (Go, mTLS) that wraps `samba-tool` for
    what the agentless way can't do well; not available for the Windows DC unless an
    equivalent (PowerShell) agent runs there, which the airgapped network may not allow.
  - Verify the decision against a lab Samba DC; note what can't be checked on Windows.
  - Result: [ADR 0010](adr/0010-active-directory.md), agentless for every feature, verified
    on the lab Samba DC; zone management on Windows is unverified and behind a setting.
- [x] **16.2** Configuration: a `directories` section for several AD domains (name, type
  `windows` or `samba`, LDAPS URLs with failover like `auth.ldap`, base DN, service account,
  TLS, Kerberos realm and KDCs, the OUs dcdash may manage, protected
  accounts and groups, self-service); completely independent of the login directory
  (`auth.ldap`), which may point to the same domain (moved to 16.3: overview tile
  and status check)
- [x] **16.3** Client for users and groups (search, read, create, change, delete) and a test
  setup: a fake for unit tests and a Samba AD DC container for integration and e2e tests;
  overview tile and status check per directory (its color: 16.10)
- [x] **16.4** Users: create (OU, sAMAccountName, UPN, names, initial password, must change
  at next logon), lock and unlock, disable and enable, delete, reset the password (optionally
  "must change"); built-in and protected accounts (Administrator, krbtgt, members of
  privileged groups) only with `admin`; API and permissions here, the page in 16.10. AD has
  no administrative lock: "lock" is disable, "unlock" clears a lockout by failed logins
- [x] **16.5** Groups: create, change (name, description, scope and type) and delete groups,
  add and remove members; built-in groups protected; API here, the page in 16.10
- [x] **16.6** DNS: AD-integrated zones and records as DNS provider type `ad` on the existing
  DNS page (Windows DNS and Samba's internal DNS), referencing a directory by name with the
  DNS server's host name; zones created and deleted as decided in 16.1 (`ad.manage_zones`).
  Samba doesn't increment the SOA serial and refuses update prerequisites, so the version
  of a zone comes from the directory (`uSNChanged`)
- [ ] **16.7** ~~The agent for the Samba DC, if 16.1 chooses it~~ Dropped: ADR 0010 chose
  the agentless way for every feature. An agent with the `DnsServer` PowerShell module is the
  fallback for zone management on Windows if the manual test there fails (later sprint).
- [x] **16.8** Self-service password change, like LTB Self Service Password: a page that
  every user of a configured directory can use without a dcdash role (directory, user name,
  current password, new password twice). The change uses the user's own credentials (LDAP or
  kpasswd, so that expired passwords and "must change" work); the domain's password policy
  is shown and its errors explained; rate limits and the domain lockout are respected, user
  names can't be enumerated, the audit log records the change without passwords; en/de
- [x] **16.9** Projects: project files name AD groups per directory; the project page shows
  them with their members
- [x] **16.10** Permissions and audit actions (module `directory`, resources for users,
  groups and OUs), navigation entry, a "Directories" page with users and groups; color for
  the overview tile; en/de, light and dark mode
- [x] **16.11** Tests: unit tests with the fake, integration and e2e tests with the Samba
  container, a manual test against a lab Samba DC (and the Windows DC, as far as possible)
  documented
- [x] **16.12** Documentation (`directories.md`, configuration, security, permission
  reference, user guide), OpenAPI, `CHANGELOG.md`

## Sprint 17 — Configuration Directory

v0.3.0 added the `directories` section and the DNS provider type `ad` without changing
`configs/config.example.yaml`, so the package installed no example and asked nothing on the
upgrade. The configuration also grows long with many switches, firewalls or clusters: it is
split into a directory of files that are merged.

- [x] **17.1** A commented `directories` example (all keys of
  `docs/configuration.md#directories`) and a DNS provider of type `ad`, in the example
  directory of 17.3 (`20_directories.yaml`, `50_dns.yaml`) that replaces
  `configs/config.example.yaml`
- [x] **17.2** Configuration directory: `-c`/`--config` names a directory. dcdash reads every
  `*.yaml` file in it (not in subdirectories, no hidden files) in alphabetical order and merges
  them into one configuration before decoding:
  - mappings are merged key by key, recursively;
  - lists are concatenated in file order, so that a switch, firewall or cluster can be added
    or removed by adding or deleting a file;
  - a scalar value set in two files is an error naming both files and lines (no silent
    override); equal values and empty values (`key:`) don't conflict;
  - unknown keys and syntax errors are reported with file name and line; an empty directory
    is an error.
  The default becomes `/etc/dcdash/config.d`. A file given to `-c` is still read alone,
  with a warning, so that existing installations keep working.
- [x] **17.3** The example as a directory `configs/config.d/`: `00_server.yaml`,
  `01_auth.yaml`, `02_audit.yaml`, `03_security.yaml`, `04_roles.yaml`, `05_log.yaml`,
  `06_metrics.yaml`, `07_global.yaml` (`status`, `data_dir` and other global settings),
  `10_projects.yaml`, `20_directories.yaml`, `30_netbox.yaml`, `40_proxmox.yaml`,
  `50_dns.yaml`, `60_dhcp.yaml`, `70_firewalls.yaml`, `80_switches.yaml`. A test checks that
  the files together contain every section of the configuration and that they validate, as
  shipped and with the commented module examples switched on.
- [x] **17.4** Packaging and migration: the `.deb` and `.rpm` packages install the files to
  `/etc/dcdash/config.d` as configuration files (optional modules disabled), the systemd
  unit, the container image and the postinstall notes use the directory; an existing
  `/etc/dcdash/config.yaml` keeps working (it is read instead of the directory while it
  exists; the rpm restores it from `.rpmsave` in `posttrans`), and the documentation
  describes moving it into the directory
- [x] **17.5** `config validate` and the start log list the files read; errors name the file
  and line
- [x] **17.6** Tests: merging (order, nested mappings, lists, conflicts, unknown keys, empty
  directory, a single file), the CLI, and the e2e and integration setups with a directory
- [x] **17.7** Documentation (configuration, admin guide, development, README),
  `CHANGELOG.md` with upgrade notes
- [x] **17.8** Overview: the heading, the UI/SSH/RDP links and the status of a tile are on one
  line again (since 15.x the links and status were on a line of their own); they wrap
  below a long name
- [x] **17.9** DNS page: the AD zones seemed missing because `/dns` showed only the first
  provider; the others were behind the provider selection. The page now lists every
  provider with its zones and its "Create zone" button; the provider selection is an
  optional filter (`/dns/<provider>`), the zone search covers all shown providers
- [x] **17.10** AD DNS: don't show an empty zone list silently. If none of the zone
  containers below `base_dn` exists or can be read, the tile and the page show an error
  naming the containers
- [x] **17.11** Switches: the https and ssh links of every switch on the switch overview become
  the same UI and SSH buttons as on the overview page (a shared `LinkButtons` component)
- [x] **17.12** Proxmox: the "Shell" link on the node tiles becomes a button like these, next
  to UI and SSH buttons for the node (`node_links` with `{node}`, or the endpoint named after
  the node)
- [x] **17.13** Overview: every DNS tile has the color of bind9, whatever the provider; the
  bottom line still names it (bind9, Cloudflare, AD DNS)
- [x] **17.14** The UI buttons open the web interface in a new tab, everywhere (all use
  `LinkButtons`)
- [x] **17.15** Directories: users and groups outside `managed_ous` are read-only. Compare DNs
  as DNs (spaces after commas, case), reject `managed_ous` entries that aren't DNs below
  `base_dn`, and say on the page which containers are managed
- [x] **17.16** Security: gorilla/websocket used a weak random generator for the mask keys
  of client frames (GO-2026-6278, GHSA-w67g-5rqw-f597; the Proxmox console is a client).
  Updated to the fixing commit `d67f41855da4`, as no release contains it yet
- [x] **17.17** Login page: a top bar with the name, version and display settings (also on
  the enrollment and password pages); below it the login tile and a tile with a button per
  self-service domain, which preselects that domain on the password change page
- [x] **17.18** Switches page like the DNS page: `/switches` shows all switches (no redirect,
  no tabs), the dropdown only filters, the device search sits on the same line, refresh at the
  top right next to the heading, larger switch names. A name opens `/switches/<name>` with
  the info and the tabs Ports and VLANs

---

## Sprint 18 — Page Layout

The DNS and Switches pages now show all their servers on one page with a filter. The other
module pages follow, with one layout: the heading on the left and the filter, search and
refresh (as an icon) in the same line on the right, every server as a section with its
UI/SSH/RDP buttons next to its name. The tables take the colors of the overview tiles.

- [x] **18.1** Messages (toasts) can be closed: error messages stay until the user closes
  them, also across page changes; success messages still disappear on their own
- [x] **18.2** DNS page: the UI/SSH/RDP buttons next to the heading of each server
- [x] **18.3** DNS page: one color for all DNS servers, the one of the DNS tiles on the
  overview; remove the colors per DNS server type
- [x] **18.4** DHCP page like the DNS page: all DHCP servers with their subnets; the server
  dropdown becomes a filter at the top right, together with the lease search from the
  "Leases" tab. A button next to each subnet shows its leases, which replaces the "Leases of a
  subnet" dropdown
- [x] **18.5** NetBox page: refresh as an icon at the top right, together with the Proxmox
  cluster filter and the DNS/DHCP comparison button; the list also shows physical machines
  and switches
  - [x] **18.5.1** The layout: all clusters (the field filters), refresh as an icon, the
    cluster filter and "Compare DNS and DHCP" at the top right
  - [x] **18.5.2** Physical machines and switches: Proxmox nodes (cluster, primary IP from
    `/cluster/status`) and switches (model, serial number) compared with their NetBox devices;
    "Update NetBox" sets the cluster, the primary IP (if assigned to the device) and the serial
    number. Devices are not created
- [x] **18.6** Switches page: the switch filter and the device search in the top line, as on
  the DNS page
- [x] **18.7** Firewalls page in the same layout
- [x] **18.8** Directories page in the same layout
- [x] **18.9** Tables on all pages in the colors of the overview tiles of their system, with a
  second, more transparent shade for alternating rows (light and dark mode)
- [x] **18.10** Top bar: remove "Overview" (the name "dcdash" leads there); order Projects,
  Directories, NetBox, Proxmox, DNS, DHCP, Firewalls, Switches; Audit log and Sessions on the
  right next to Documentation

---

## Sprint 19 — Backups

- [x] **19.1** docs/netbox.md: list all object permissions the NetBox token needs, per object
  type and action, including the project tags (tags, prefixes, IP ranges, VLANs, interfaces)
  and the device comparison
- [x] **19.2** Project tags without prefix: the tag of project `webshop` is `webshop` in
  Proxmox and NetBox (was `project-webshop`). Only tags that name a configured project are
  project tags. Existing `project-<name>` tags are still recognized; NetBox tags are renamed,
  guest tags are replaced at the next change of the guest's projects. A project must not be
  named like `netbox.tag`
- [x] **19.3** Backup repositories: `backups.switches` and `backups.firewalls`, each a git
  repository in `<data_dir>/backups/switches` and `<data_dir>/backups/firewalls` (go-git, no
  `git` binary); one commit per backup; optional push to an upstream over SSH with a deploy
  key and a pinned host key (`known_hosts`)
- [x] **19.4** Switch backups: the running configuration of an Aruba CX switch; a "Backup"
  button on the details page creates, stores and downloads it; a central "Backup" button on
  the Switches overview backs up all switches the user may back up. Permission
  `switch:<name>:backup:write`, audit `switch.backup`
- [x] **19.5** Firewall backups: the OPNsense `config.xml`, buttons as for switches. Permission
  `firewall:<name>:backup:write`, audit `firewall.backup`
- [x] **19.6** Scheduled backups: `backups.schedule` (daily time, for example `"02:00"`) backs
  up all switches and firewalls; audited with the actor `dcdash` and the source `system`
- [x] **19.7** Dependency audit: update `cross-spawn` to 7.1.2 (GHSA-ghv9-86vm-4v8m,
  GHSA-m6qr-m48x-3xhh; dev tooling only)

## Sprint 20 — Snapshots and Proxmox backups

- [x] **20.1** Library updates: Go modules (lego 5.9.0, miekg/dns 1.1.74, x/crypto 0.60.0,
  modernc sqlite 1.64.0 and indirect modules), npm packages within their major versions,
  Node 26.14.0; check whether TypeScript 7 works with vue-tsc (it doesn't: vue-tsc 3.4 can't
  load TypeScript 7, so TypeScript stays at 6.0)
- [x] **20.2** Guest page in tabs (`?tab=`): "Overview" (the details, usage, disks and network
  devices), "Options", "Configuration", "Backups", "Snapshots"
- [x] **20.3** Snapshots: list, create (name, description, with RAM for running VMs), roll
  back and delete; "Snapshot" button in the guest actions (list and details page). Permission
  `read` to list, `write` to create, roll back and delete; audit `proxmox.snapshot.*`
- [x] **20.4** Backups: list the backups of a guest on all backup storages (optionally limited
  by `proxmox.clusters[].backups.storages`); create a backup (storage, mode, notes,
  protection); "Backup" button in the guest actions. Permission `read` to list, `operate` to
  create; audit `proxmox.backup.create`
- [x] **20.5** Restore a backup: over the guest (stopped, extra confirmation) or as a new
  guest (ID, storage and pool as for creating guests). Permission `admin` on the guest (and
  on the new ID); audit `proxmox.backup.restore`
- [x] **20.6** Delete a backup (not protected ones). Permission `admin`; audit
  `proxmox.backup.delete`
- [x] **20.7** Browse the content of a backup on a Proxmox Backup Server (file-restore) and
  download single files. Permission `console`; audit `proxmox.backup.download`
- [x] **20.8** Download selected files and directories of a backup as an archive: tar,
  tar.gz, tar.xz or zip

## Sprint 21 — Switch overview and console text input

- [x] **21.1** Switches overview: small gaps between the switch tiles
- [x] **21.2** Switches: an exclamation mark icon next to the UI/SSH buttons when the running
  configuration differs from the startup configuration (not saved), with a tooltip
  - [x] **21.2.1** Saving the configuration as the first request of a client sent
    `from=/fullconfigs/running-config` without the API prefix (HTTP 400)
  - [x] **21.2.2** Compare in CLI format (`/configs/...`): on the test switch the JSON forms
    differ right after a save (default QoS DSCP map entry). The comparison takes about 10 s, so
    it has its own endpoint (`GET /api/v1/switches/{switch}/config/state`) and the pages load
    it in the background
- [x] **21.3** Proxmox console: a text box with a "Send" button next to it that types its text
  into the console (noVNC for VMs, termproxy for containers). Backslash escapes for special
  characters (for example `\n`, `\t`, `\\`); permission `console`
- [x] **21.4** NetBox VM lookup by `netbox.vmid_field`: check that the returned VMs really
  carry the VMID (NetBox ignores a custom field filter whose filter logic is disabled, or a
  field that doesn't exist or isn't assigned to virtual machines, and then returns all VMs of
  the cluster). If the filter was ignored, log a warning naming the likely cause and fall
  back to the lookup by name
- [x] **21.5** NetBox page: include Proxmox templates in the comparison (they were left out and
  showed as "Only in NetBox") and show their state as "Template"
- [x] **21.6** Switches: a button on the overview opens a page with the dependency tree of
  the switches. Switches are linked by their LLDP neighbors that are other known switches
  (by system MAC, host name or management address); the root is the switch with the most
  such links and can be changed. Other devices are leaves below their port, with their MAC
  address, IP addresses (ARP tables of the switches, LLDP management address) and, if
  available, their name from NetBox (MAC address objects, needs `netbox:<name>:ipam:read`).
  Ports to other switches that dcdash doesn't know show their LLDP neighbor and the devices
  behind them. Permissions: switch and port `read`

## Sprint 22 — Switch dependency tree as a graph

- [x] **22.1** Switches: show the dependency tree as a graph (layout with d3-hierarchy, drawn
  as SVG) instead of the tables: switches, their ports and the devices as leaves with MAC
  address, IP addresses and NetBox name. Ports with many devices start collapsed and can be
  expanded, redundant links between switches are dashed, the graph can be zoomed and moved.
  The list view stays as an accessible alternative
- [x] **22.2** Backups: encrypt the backups with OpenPGP before they are committed, for the
  switch and the firewall repository independently. A config option per repository lists the
  recipients (fingerprints of public keys in dcdash's keyring); without it nothing changes.
  The files become `<device>.<ext>.asc` (ASCII armor), the plain files are removed from the
  tree, and an unchanged configuration still makes no commit (dcdash compares a hash of the
  plain text kept outside the repository). A recipient missing from the keyring, expired,
  revoked or without an encryption key fails the backup: nothing is stored in plain text.
  Downloads return the encrypted file. A page manages the keyring: list keys, add keys by
  uploading a file or from a configurable keyserver (HKPS, by fingerprint or email address),
  delete keys; permissions `system:core:backupkeys:read` and `:write`, audited
- [x] **22.3** Switches overview: full width, two rows per switch (per stack member): the four
  uplink (SFP) ports on the left, a small gap, then up to 24 columns of copper ports (odd
  ports above, even below), so the port columns of all switches line up

## Sprint 23 — BIND key files, graph display modes

- [x] **23.1** bind9 and ACME `rfc2136`: `tsig_secret` accepts the BIND key file (as written
  by `tsig-keygen`, `ddns-confgen` or `rndc-confgen -a`); the key name and algorithm come from
  it, `tsig_key` selects one of several keys. A secret that isn't base64, a missing key name
  or an algorithm that doesn't match the file stops dcdash at startup with a clear message
- [x] **23.2** bind9: key material is configured like all other secrets: `rndc.key`
  (`"file:/path"`, checked to be a key file) and `sftp.private_key` replace `rndc.key_file` and
  `sftp.private_key_file`, which still work with a deprecation warning
- [x] **23.3** Switches: in the dependency graph, one toggle button replaces "Show all devices"
  and "Hide all devices", and a second one switches between "Switches only" (only switches
  and the ports linking them) and "Switches and devices"; both are off while a filter is set
- [x] **23.4** Switches: the dependency graph can be shown in full screen (the graph with its
  buttons, Escape ends it) and downloaded as a PNG image as it is shown (styles inlined, twice
  the size, scaled down for very large graphs)
- [x] **23.5** Dependency updates before the release: lego 5.10.0, GoReleaser 2.20.6, jsdom
  31.1.0, vue-i18n 11.4.28 (TypeScript 7 held back: vue-tsc does not support it yet)

---

## Workflows — design draft (Sprints 24–27)

dcdash connects several systems in one task, for example the creation of a guest with its
NetBox entry, DHCP reservations and DNS records. Today this is hard-coded: the creation job
(`internal/proxmox/jobs.go`, 10.7.1, 11.14, 12.3.1) is a fixed list of steps, kept in memory.
Workflows replace this with processes that an administrator defines in YAML or JSON files,
using the actions that dcdash offers, and forms (Vueform) that ask the user for input.

Decisions marked **(proposed)** are what Sprints 24–27 assume; **(decided)** ones were
agreed with the user. The open questions below are to be decided before work starts. A
changed decision amends the sprints.

### Proposed decisions

- **Engine (proposed):** an engine of our own in `internal/workflow` for a BPMN 2.0 subset,
  with the BPMN element names and semantics but a YAML/JSON notation. Reasons: the embeddable
  Go engine (`nitram509/lib-bpmn-engine`) is beta, works in memory only and reads BPMN XML;
  external engines (Camunda/Zeebe, Temporal) break the single-binary deployment.
- **Elements in the first version (proposed):** start and end event; service task (calls an
  action); user task (shows a form); exclusive gateway (conditions) and parallel gateway
  (fork and join); timer intermediate event (wait); polling service tasks (repeat the action
  until a condition on its result holds, ADR 0011 amended in 24.5); error
  boundary event on tasks; compensation; call activity (one workflow uses another).
- **Compensation (decided, W7):** the designer decides. An action may offer an undo action
  (delete the DNS record it created, ...), and a task may name its compensation. It runs only
  where the designer places it, with an error boundary event and a compensation throw
  event (BPMN semantics: completed tasks are compensated in reverse order). Nothing is
  undone implicitly; a failure without an error path stops the instance with an incident.
- **Expressions (proposed):** `expr-lang/expr` (MIT) for conditions and input/output
  mappings, for example `${form.hostname + "." + vars.zone}`. Sandboxed: no functions other
  than a fixed set, a limit on run time and size.
- **Definitions (decided, W2):** files only, one file per workflow in `/etc/dcdash/workflows` and one per
  form in `/etc/dcdash/forms` (like the project files, 12.8), reloaded on change, versioned:
  a running instance keeps the version it was started with. A published JSON Schema lets
  editors validate the files; `dcdash workflow validate` checks them (actions exist,
  references resolve, expressions compile, every path reaches an end).
- **Actions (decided, W1):** a curated registry in which every module registers its actions with an ID
  (`proxmox.guest.create`, `dns.record.create`, `dhcp.reservation.create`, `netbox.vm.sync`,
  ...), input and output schema, required permission, audit action and an optional
  compensating action. The HTTP handlers and the engine call the same action code, so the
  permission check and the audit entry happen in one place. Long-running actions (Proxmox
  tasks) report progress and are awaited by the engine. There is no generic access to the
  OpenAPI operations.
- **Identity (proposed):** an instance runs as the user who started it. Every action checks
  that user's permissions when it runs (with the roles from the last login).
- **User tasks (decided, W4):** always for the user who started the instance; no
  assignment to other users or roles, no approvals, no notifications. A user who closes the
  browser finds the waiting forms again under "My open tasks" on the workflows page.
- **Workflows page and UI slots (decided, W5):** a "Workflows" page lists every workflow the
  user may start. Besides that, a workflow can place a button on the existing pages: dcdash
  pages offer named **slots** (for example `proxmox.cluster.toolbar`,
  `proxmox.guest.actions`, `dns.zone.toolbar`, `dhcp.subnet.actions`,
  `switches.port.actions`, `projects.project.toolbar`), each with a documented context (the
  cluster, the guest and its VMID, the zone, ...). A workflow lists the slots it appears in
  with label (en/de), icon (Font Awesome, 15.9) and an optional condition on the context;
  the button is shown if the user may start the workflow, and the context becomes the
  start variables. The hard-coded "Create" button and the creation wizard are removed and
  replaced by the shipped `create-guest` workflow in the slot `proxmox.cluster.toolbar`.
- **Triggers (decided, W3):** besides the manual start (workflows page, UI slots): schedules,
  API calls (webhooks) and dcdash events (Sprint 27).
- **Service identity (decided, W9):** a workflow started by a schedule, a webhook or an event
  has no user. Its definition names a `run_as` role from the configuration; the actor in the
  audit log is `workflow:<name>` with the source `system` (like the scheduled backups,
  19.6). Such workflows cannot contain user tasks, because user tasks belong to the starter
  (W4); `validate` rejects them.
- **API tokens (decided, W9):** dcdash has none yet. Tokens are created by `root` (web
  interface and CLI), bound to one role, stored hashed, with an expiry and a list of the
  workflows they may start; every use is audited. Webhooks from systems that sign instead
  of sending a token (NetBox webhooks) are checked with an HMAC secret.
- **Events (decided, W9):** every state change already writes an audit entry with structured
  data; the events are these audit entries after their action succeeded (`proxmox.guest.delete`,
  `dns.record.create`, `switch.port.update`, `netbox.*`, ...). A workflow subscribes with the
  action name and an optional condition. Events caused by a workflow carry its instance ID;
  a depth limit stops loops.
- **Diagram (decided, W6):** read-only, drawn by dcdash as SVG like the switch graph (22.1),
  for a definition and with the live state of an instance. No BPMN XML.
- **Data sources (decided, W8):** forms can select from Proxmox (clusters, nodes, templates,
  ISOs, storages, bridges and VLANs, free VMIDs), NetBox (VLANs, prefixes, free IP
  addresses, sites, tenants, devices), DNS zones, DHCP servers and subnets, directory OUs and
  groups, projects, switches with their ports and port configuration, firewalls and their
  aliases. Use case: onboarding new hardware, which finds the device's switch port, sets
  its VLAN and adds its IP addresses to firewall aliases depending on its purpose.
- **Persistence (proposed):** instances, tokens, variables and history in SQLite; secret
  variables (passwords from forms) encrypted like the other secrets (3.2) and never shown
  in the history or the audit log. After a restart, waiting instances resume; a service
  task that was running is retried only if its action is marked idempotent, otherwise the
  instance stops with an incident that an administrator retries or cancels.
- **Forms (proposed):** Vueform (MIT) with its JSON schema, written in YAML. Vueform Builder
  (the drag-and-drop designer) is a commercial product and is not used; a preview page
  shows a form while it is written. Labels and messages per language (`{en: ..., de: ...}`),
  a Tailwind theme with dark mode, bundled into the binary (15.8). The backend validates
  every submitted form again (the browser's validation is not trusted).
- **Permissions (proposed):** `workflow:<name>:definition:read` (see it), `:instance:operate`
  (start it, see and continue own instances), `:instance:admin` (see and cancel all
  instances, retry incidents). Audit: `workflow.start`,
  `workflow.task.complete`, `workflow.cancel`, `workflow.incident.retry`; the actions write
  their own entries with the instance ID.

### Open questions

- ~~**W1 Actions**~~ decided 2026-12-11: curated registry.
- ~~**W2 Definitions**~~ decided 2026-12-11: files only.
- ~~**W3 Triggers**~~ decided 2026-12-11: schedules, API/webhooks and dcdash events.
- ~~**W4 Assignment**~~ decided 2026-12-11: the starter only.
- ~~**W5 Creation wizard**~~ decided 2026-12-11: replaced by `create-guest`; workflows page
  and UI slots.
- ~~**W6 Diagram**~~ decided 2026-12-11: read-only SVG diagram.
- ~~**W7 Compensation**~~ decided 2026-12-11: the designer decides.
- ~~**W8 Data sources**~~ decided 2026-12-11: all modules, including switch ports and
  firewall aliases.
- ~~**W9 Service identity, API tokens, events**~~ decided 2026-12-11: as proposed.

## Sprint 24 — Workflow engine

- [x] **24.1** Refine the design draft with the user: decide W1–W9, amend Sprints 24–27
- [x] **24.2** ADR 0011: workflow engine, notation, expressions, persistence, identity
  ([ADR 0011](adr/0011-workflow-engine.md))
- [x] **24.3** Definition format: YAML/JSON model of the BPMN subset, JSON Schema, loader for
  `/etc/dcdash/workflows` with reload and versions, configuration (`workflows` section),
  `dcdash workflow validate`
- [x] **24.4** Expressions with `expr-lang/expr`: variables, input and output mappings,
  conditions, a fixed set of functions, limits; the loader and `dcdash workflow validate`
  compile every expression
- [x] **24.5** Action registry: interface (ID, schemas, permission, audit, compensation,
  idempotency, progress), and the first actions: Proxmox guest create, start, stop, delete;
  DNS record create and delete; DHCP reservation create and delete; NetBox write-back of a
  guest; switch port configuration (VLANs, description, enable) and MAC search; firewall
  alias entries add and remove. The existing handlers call the same code; the loader and
  `dcdash workflow validate` check that the actions exist
  - [x] **24.5.1** Polling moves from the timer event to the service task (`poll` with
    `until`, `every`, `timeout`): a condition on instance variables can't change while a
    timer waits (ADR 0011 amended)
  - [x] **24.5.2** Package `action`: specs (ID, input and output types, idempotent, undo),
    binding to the modules, strict input decoding, error codes, registry; the loader and
    `validate` reject unknown actions and polls of actions that aren't idempotent
  - [x] **24.5.3** DNS: `dns.record.create` (undo `dns.record.delete`), `dns.record.delete`
  - [x] **24.5.4** DHCP: `dhcp.reservation.create` (undo `dhcp.reservation.delete`),
    `dhcp.reservation.delete`
  - [x] **24.5.5** Switches: `switch.mac.find`, `switch.port.get`, `switch.port.configure`
    (undo: the changed settings of the port before the change)
  - [x] **24.5.6** Firewalls: `firewall.alias.add` (undo `firewall.alias.remove`),
    `firewall.alias.remove`: entries of an existing alias; the undo removes only the
    entries the alias didn't have
  - [x] **24.5.7** NetBox: `netbox.guest.sync` (write-back of a guest; needs write on the
    guest or `netbox:<name>:sync:write`)
  - [x] **24.5.8** Proxmox: `proxmox.guest.start`, `proxmox.guest.stop`, `proxmox.guest.delete`,
    `proxmox.guest.create` (returns when the creation job has ended, with the MAC addresses
    of the guest; without reservations and records, which workflows add with the DHCP and
    DNS actions). Action specs name their secret input fields (`password`)
- [x] **24.6** Engine: tokens, service tasks, exclusive and parallel gateways, end events,
  error boundary events, timer events, call activities; limits (instances per user, run
  time, loops). The engine works on a `Store` interface (in memory for the tests, SQLite in
  24.7); retries apply to the codes `unavailable`, `backend` and `timeout` with a doubling
  delay; user tasks are an incident `not_supported` until Sprint 25, throw events until 24.8
- [x] **24.7** Persistence: SQLite migrations for instances, tokens, variables (secrets
  encrypted), history; resume after restart; incidents with retry and cancel. The engine
  runs in dcdash with the SQLite store and resolves the starter's roles from the directory
  (at most every 5 minutes; the break-glass account keeps root). Secret values only come
  with forms: secret form fields are encrypted in 25.3; until then the completions for
  compensation leave out the secret input fields of actions
- [x] **24.8** Compensation: undo actions in the registry, compensation of tasks, error
  boundary events and compensation throw events (W7). A throw event undoes the completed
  tasks (or one, `task:`) in reverse order with the task's compensation task or else the
  undo action of its action; a failed compensation is an incident, the retry continues
  with the tasks left. `validate` refuses a `task:` without either
- [x] **24.9** API: list definitions, start, list and show instances (history, variables
  without secrets), cancel, retry; permissions and audit; OpenAPI
  - [x] **24.9.1** Secret start variables (`writeOnly` or `format: password` in the input
    schema): encrypted with the vault keyring in the database (instance ID as additional
    data), shown as `[secret]` by the API, deleted when the instance ends. Secret form fields
    and action outputs follow with the forms (Sprint 25).
- [x] **24.10** Web interface: "Workflows" page in the navigation with every workflow the user
  may start, start (without forms: start variables as a simple form generated from the
  input schema), instance list and detail with the steps; en/de, light and dark mode
  - Field labels and hints are the `title` and `description` of the schema properties
    (strings, as JSON Schema requires); bilingual labels come with the forms (Sprint 25).
    The instance page reloads every 3 s until the instance ends.
- [x] **24.11** Tests: engine unit tests (every element, restart, compensation), actions
  against the existing fakes (pvefake, Kea, bind9, nbfake), e2e test of a workflow
  - Engine tests run with the memory and the SQLite store; the DNS actions also run against
    bind9 (`TestBindRecordActions`, integration); `zz-workflows.spec.ts` starts the
    workflow `e2e-dns` of `server.sh`, follows it to its end, and cancels one with an
    incident.
- [x] **24.12** Documentation: `docs/workflows.md` (notation, elements, expressions, every
  action with its inputs and outputs, examples), configuration, permission reference
  - `docs/workflows_test.go` checks that every action is described with all input fields and
    that the example is a valid workflow; the page is in the documentation menu.

## Sprint 25 — Workflow forms (Vueform)

- [x] **25.1** Vueform integration: package, Tailwind theme with dark mode, en/de, bundled
  (no external URLs), license in the third-party notices; check accessibility (axe) of
  every element in both themes
  - [x] **25.1.1** The axe check of every element in both themes runs in the browser tests
    with a start form that has all of them (25.9): forms are shown from 25.7 on
- [x] **25.2** Form definitions in `/etc/dcdash/forms` (YAML/JSON, Vueform schema), allowed
  elements and validation rules, labels per language, loader, `validate`; the form fields
  become known variables, so that expressions in workflows with forms are checked for
  unknown names too (until then they accept any name, 24.4)
- [x] **25.3** User tasks: a form per task for the user who started the instance, variables
  from the form (secret fields encrypted), default values from expressions
- [x] **25.4** Server-side validation of the submitted data with the rules of the form
- [x] **25.5** Data sources for selections (W8): an API that returns the options with the
  user's permissions, usable from Vueform's `items`; dependent fields (for example the
  nodes of the chosen cluster, the ports of the chosen switch). Sources: Proxmox, NetBox,
  DNS, DHCP, directories, projects, switches and ports, firewalls and aliases
- [x] **25.6** "My open tasks" on the workflows page: the forms waiting for the user, to
  continue an instance after the browser was closed
- [x] **25.7** Start forms: a workflow can open with a form instead of the generated one
  (24.10)
- [x] **25.8** Form preview for designers (permission `workflow:*:definition:read`)
- [x] **25.9** Tests (validation in Go and in the browser, data sources, e2e of a workflow
  with forms) and documentation

## Sprint 26 — Guest creation as a workflow, diagram

- [x] **26.1** UI slots: the slot model (name, context, documented per slot), `ui` entries in
  workflow definitions (slot, label en/de, icon, condition), an API that returns the buttons
  of a page for the user, a `WorkflowButtons` component in the slots of the Proxmox, DNS,
  DHCP, NetBox, switch, firewall, directory and project pages; validation of slot names
  and icons in `dcdash workflow validate`
- [x] **26.2** Shipped workflow `create-guest` with its forms in `configs/workflows` and
  `configs/forms`: the steps of the creation wizard (guest, network and login, DHCP, DNS,
  NetBox, projects, start) with compensation, in the slot `proxmox.cluster.toolbar`. Remove
  the static "Create" button, the creation wizard and the hard-coded creation job (the
  actions of 24.5 stay); packages install the shipped workflows like `config.d`
- [x] **26.3** Further example workflows: "onboard new hardware" (find the switch port by MAC,
  set its VLAN by purpose, DHCP reservation, DNS, add the addresses to firewall aliases,
  NetBox), "delete a guest with its DNS, DHCP and NetBox entries", "new project: AD group,
  NetBox tag, VLAN"
- [x] **26.4** Read-only diagram (SVG, layout like 22.1) of a workflow and of an instance's
  state (W6); list view as accessible alternative
- [x] **26.5** Remaining actions of the registry (all modules)
  - [x] **26.5.1** Directories: `directory.group.create` (undo `directory.group.delete`),
    `directory.group.delete`, `directory.group.members`
  - [x] **26.5.2** Switches: `switch.vlan.create` (undo `switch.vlan.delete`), `switch.vlan.delete`
  - [x] **26.5.3** NetBox: `netbox.tag.create` (undo `netbox.tag.delete`), `netbox.tag.delete`
  - [x] **26.5.4** DNS `dns.record.find`, Proxmox `proxmox.guest.get` (lookups for the examples)
  - [x] **26.5.5** `action.ErrNothingToUndo`: a run that changed nothing counts as undone
- [x] **26.6** Documentation of the sprint (`workflows.md`, user and admin guide, `CHANGELOG.md`);
  no release: the workflow feature, triggers included, ships as a whole in v0.11.0 (Sprint 27)

## Sprint 27 — Workflow triggers

- [x] **27.1** Service identity: `run_as` role in workflow definitions, actor
  `workflow:<name>` with the source `system`; `validate` rejects user tasks in workflows
  with non-manual triggers (W9)
  - [x] **27.1.1** A workflow with `run_as` has no user tasks (triggers will require
    `run_as`); a user task in a called workflow is the incident `not_supported`
  - [x] **27.1.2** Roles may have no groups: such a role is given to no user
- [x] **27.2** Schedules: cron expressions with time zone, no overlapping runs unless allowed,
  next and last run on the workflows page
- [x] **27.3** API tokens: create (by `root`, web interface and `dcdash token` CLI), bound to a
  role and to the workflows they may start, stored hashed, expiry, revoke, audit of every use;
  `POST /api/v1/workflows/{name}/start` with a bearer token, input checked against the input
  schema
  - [x] **27.3.1** Decision: a token is a service account; its instances run as the token's
    role, not as `run_as` (ADR 0011 amended); no user tasks
  - [x] **27.3.2** Admin page **API tokens** (root only) with the secret shown once
- [x] **27.4** Webhooks: per-workflow endpoints with an HMAC secret (for example NetBox
  webhooks), mapping of the payload to start variables by expressions
  - [x] **27.4.1** Decision: the secrets are in the configuration (`workflows.webhooks`,
    type secret), not in the workflow files, which users with `definition:read` see; one
    webhook can start several workflows, each with a condition `when`
  - [x] **27.4.2** `triggers` in `docs/workflow.schema.json` (schedules were missing)
- [x] **27.5** Events: audit entries of successful actions published to subscribed
  workflows, with conditions; instance ID in events caused by workflows, depth limit
  - [x] **27.5.1** Decision: delivered in memory, in order, at most once; the depth is
    kept in the starter of an instance (`workflows.max_event_depth`, default 3)
- [x] **27.6** Permissions and audit, tests (schedules, tokens, webhook signatures, event
  loops), OpenAPI, documentation (`workflows.md`, security, configuration)
  - [x] **27.6.1** The workflow actions in the audit reference of `security.md`; the
    triggers and tokens in `permissions.md`, the user guide and the admin guide
- [x] **27.7** Manual test of `create-guest` and the example workflows against the real
  Proxmox, NetBox, Kea and bind9 — *moved to 28.8*: the test environment isn't available
  before the editors are done, and the release now comes with Sprint 28
- [x] **27.8** Review of the documentation of the whole workflow feature (Sprints 24–27),
  `CHANGELOG.md`, dependency updates, tag `v0.11.0` — review and updates done; the final
  checks and the tag *moved to 28.9*

## Sprint 28 — Workflow and form editors, release v0.11.0

Design tools in the browser: they check what is written and show the result, but don't save
(decided 2026-12-12). The files on the server stay the only source (ADR 0011, W2); designers
download or copy the result and deploy it as before. Both editors need
`workflow:*:definition:read`, like the form preview.

- [x] **28.1** Code editor component: CodeMirror 6 (MIT) with YAML highlighting, line numbers,
  search, lint markers, light and dark theme, keyboard and screen reader use; the `yaml`
  library (ISC) for the positions of elements; `NOTICE.md`
- [x] **28.2** Server check for the editor: `POST /api/v1/workflow-editor/check` with the
  content returns the problems with their lines (the published schema, the parser, actions,
  forms, data sources, `run_as`, webhooks, called workflows) and the diagram;
  `GET /api/v1/workflow-editor/catalog` lists the actions with their input and output
  fields, the forms, roles, webhooks, slots and workflows for the dialogs
- [x] **28.3** Workflow editor page: the editor on the left, the diagram on the right (one
  below the other on narrow screens); checked while typing, problems as lint markers and in a
  list; the last valid diagram stays while the text is invalid; new from a template, open a
  loaded workflow, download, copy; the text is kept in the browser until it is discarded
- [x] **28.4** Element palette: a button per element type (start and end events, service
  and user tasks, gateways, timer, boundary and throw events, call activity) and for
  triggers; each opens a dialog for the element's properties (ID, names in English and
  German, next elements, action with its input fields, form, flows with conditions, ...)
  and inserts the element as YAML
- [x] **28.5** Diagram and text together: clicking an element of the diagram (or pressing
  Enter on it) selects its YAML and opens its dialog with the current properties; the
  dialog replaces the element's text; the element at the cursor is marked in the diagram
- [x] **28.6** Form editor: the code editor on the left, the rendered form on the right
  (with live data sources), checked while typing with lint markers; replaces the form
  preview page and keeps its check of entered values; new, open a loaded form, download,
  copy
- [x] **28.7** Tests (Go, vitest, e2e with accessibility checks), English and German texts,
  light and dark mode, OpenAPI, documentation (`workflows.md`, user guide), ADR 0011 and
  0012 amended: editors are design tools, the files remain the source
- [x] **28.8** Manual test of `create-guest`, the example workflows and the triggers against
  the real Proxmox, NetBox (including a webhook), Kea and bind9 (from 27.7)
  - [x] **28.8.1** NetBox 4.x webhooks send `object_type` (`virtualization.virtualmachine`),
    not `model`: example condition in `workflows.md` and the webhook test corrected
  - [x] **28.8.2** Directories: an entry of `managed_ous` is always a container, also
    `CN=Users` (a critical system object on Windows, which the filter left out, so no user
    could be created); a hint in the create dialogs when there is no container
  - [x] **28.8.3** The workflow editor opened workflows with forms as the stored version
    (a JSON bundle of the workflow and its forms) and called them invalid: the API returns
    the file; a test checks the shipped and example workflows against the schema
  - [x] **28.8.4** PTR records: data source `dns.reversezones` (only `in-addr.arpa` and
    `ip6.arpa` zones) for the reverse zone in `create-guest` and `delete-guest`
  - [x] **28.8.5** `create-guest`: a VM without image that boots from the network (source
    `empty` of `proxmox.guest.create`, for PXE); the refused VM ID and VLAN name the allowed
    ranges; German description of the password as a sentence
  - [x] **28.8.6** Icons: Start like the other start buttons (power), Definition
    (chart-gantt), workflow editor (file-pen), form editor (pen-to-square), back to the
    workflows (arrow-left); visible checkboxes and a hint for the workflows of an API token
  - [x] **28.8.7** Form rule `vmid:<field>`: a VM ID (100–999999999) in the browser and on the
    server, which also checks it against the ranges of the cluster (data source
    `proxmox.vmids`) and names them (field error `range`); used by `create-guest`
  - [x] **28.8.8** Findings of the second manual test: forward zones only for the A record
    (`dns.forwardzones`); rules of number fields in the browser; a multiselect names its
    chosen options; workflow buttons and the way back as icon buttons
  - [x] **28.8.9** Findings of the third manual test: all links back to a page are buttons
    with an arrow; workflow buttons as large as their neighbours (`size`); slot
    `proxmox.guest.delete` lets a workflow take over the Delete button of a guest
    (`delete-guest`)
- [x] **28.9** Review of the documentation, `CHANGELOG.md`, dependency updates (Go modules,
  npm packages, GitHub Actions, container base images), tag `v0.11.0` (from 27.8)

## Sprint 29 — API tokens for the whole API, Foreman proxy plugins

Foreman's smart proxy can use only one DNS and one DHCP server, and has no Cloudflare
provider. The plugins in `joernott/dcdash-foreman_proxy` (one gem, `dns_dcdash` and
`dhcp_dcdash`) send Foreman's DNS and DHCP changes to dcdash, which forwards them to the
provider of each zone and the server of each subnet. They need synchronous calls, so API
tokens become a way to use the whole REST API (decided 2026-12-16): everything the
interface can do is also available to scripts, with the permissions of the token's role.

- [x] **29.1** Tokens for the REST API: a token can be allowed the API (`api`), in
  addition to or instead of its workflows; `dcdash token create --api`, a checkbox in the
  administration; migration of the token table (existing tokens stay workflow-only)
- [x] **29.2** Bearer authentication: a valid token with `api` authenticates every request
  under `/api/v1` as its role (`token:<name>`, source `token`), without a session or a CSRF
  token; refused tokens audited as `api_token.use`; the last use written at most once a
  minute; endpoints bound to a person (own sessions, TOTP, preferences, password change,
  user tasks, console, starting a workflow outside `/start`) refuse tokens
- [x] **29.3** DNS: the record list can be filtered by `name` and `type`
- [x] **29.4** DHCP: next server and boot file name of DHCPv4 reservations (API, dialog,
  workflow actions)
- [x] **29.5** DHCP: the option data of each subnet (for example routers and name servers)
  in the subnet list
- [x] **29.6** Tests, English and German texts, light and dark mode, OpenAPI (bearer for
  all endpoints), documentation (security, API tokens, a page on the Foreman integration)
- [x] **29.7** Manual test with the Foreman proxy plugins against the real bind9,
  Cloudflare and Kea; documentation review, `CHANGELOG.md`, dependency updates, tag `v0.12.0`
  - [x] **29.7.1** `file:` secrets: remove all trailing line breaks (a blank last line in
    the Cloudflare token file broke the authentication)
  - [x] **29.7.2** DHCP: a reservation that Kea reports as a duplicate but stores anyway
    counts as created (checked after one second)
  - [x] **29.7.3** bind9: recognize refused zone transfers (`bad xfr rcode: 5`) as refused
    by the backend, with the hint on `allow-transfer`

## Sprint 30 — UEFI HTTP boot for the Foreman proxy plugins

UEFI HTTP boot of a Debian installer failed: the installer's `network-preseed` loads a DHCP
boot file name (the `file` field) that contains `://` as a preseed file, so it loaded
GRUB's `boot.efi` and stopped. UEFI firmware takes the boot URL from option 67
(boot-file-name) first; the installer neither requests option 67 nor reads it. So a
reservation can carry the HTTP boot URL in option 67 instead of the `file` field
(decided 2026-12-18 after a manual test with option 67 in Stork).

- [x] **30.1** DHCP: the boot file option (option 67, `boot-file-name`, always sent) of
  DHCPv4 reservations: API field `bootFileOption`, dialog, list, workflow action
  `dhcp.reservation.create`, audit details
- [x] **30.2** Kea: keep `always-send`, `never-send` and `csv-format` of option data when
  dcdash updates a reservation (they were dropped)
- [x] **30.3** Tests, English and German texts, light and dark mode, OpenAPI, documentation
- [ ] **30.4** smart_proxy_dcdash: `http://` and `https://` boot files as `bootFileOption`
  (plugin release); `CHANGELOG.md`, dependency updates, tag `v0.12.1`
