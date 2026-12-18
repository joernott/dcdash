# Changelog

All notable changes to dcdash are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.12.1] - 2026-12-18

### Added

- DHCP: the **boot file option** (option 67, `boot-file-name`, always sent) of DHCPv4
  reservations, in the API (`bootFileOption`), the reservation dialog and list, and the
  workflow action `dhcp.reservation.create`. For UEFI HTTP boot: the firmware takes the boot
  URL from option 67, while the Debian installer loads a URL in the `file` field as its preseed
  file and stopped with "the preconfiguration file may be corrupt". smart_proxy_dcdash 0.1.2
  uses it for `http://` and `https://` boot files.

### Changed

- Dependencies: Vue 3.5.48, vue-router 5.7.5, @vitejs/plugin-vue 6.1.2, Playwright 1.66.1.
  TypeScript stays at 6.0: typescript-eslint doesn't support TypeScript 7 yet.

### Fixed

- DHCP: saving a reservation dropped the flags `always-send`, `never-send` and `csv-format`
  of its option values.

## [0.12.0] - 2026-12-17

### Upgrade notes

- **Database:** migration 0010 adds the column `api` to the API tokens. Existing tokens keep
  starting their workflows only; create a token with `--api` for the whole REST API.
- **Foreman:** the smart proxy plugins `dns_dcdash` and `dhcp_dcdash`
  ([joernott/dcdash-foreman_proxy](https://github.com/joernott/dcdash-foreman_proxy)) need
  this version. Give their token a role of its own, see [docs/api.md](docs/api.md).

### Added

- API tokens for the whole REST API: a token created with `--api` (or the checkbox *Allow
  the whole REST API*) authenticates every request under `/api/v1` with the permissions of
  its role, without a session or a CSRF token. Changes are audited with the actor
  `token:<name>`; endpoints bound to a person refuse tokens with `session_required`. See
  `docs/api.md`.
- DNS: the record list takes the filters `name`, `type` and `content`.
- DHCP: DHCPv4 reservations have a next server and a boot file name (for PXE and HTTP boot),
  in the API, the reservation dialog and the action `dhcp.reservation.create`.
- DHCP: the subnet list of the API returns the option data of each subnet.
- Documentation: the page *REST API and API tokens*, with the role and token for the Foreman
  smart proxy plugins in `joernott/dcdash-foreman_proxy`.

### Changed

- DHCP: when Kea reports a new reservation as a duplicate, dcdash checks after one second
  whether Kea stored it anyway (a Kea bug, Stork shows it too) and then reports success; the
  audit entry has `duplicateReported`.
- Dependencies: go-git 5.19.5, goldmark 1.8.8, golang.org/x/crypto 0.62.0, pinia 4.1.1,
  Vite 8.4.4, vue-i18n 11.5.2, vue-router 5.7.2, vue-tsc 3.4.3. TypeScript stays at 6.0:
  typescript-eslint doesn't support TypeScript 7 yet.

### Fixed

- DNS (bind9): a refused zone transfer (`allow-transfer` without the TSIG key) is reported as
  "the DNS backend refused the request", with the hint on `allow-transfer` in the log,
  instead of "DNS request failed": the rcode that miekg/dns reports as a number is now
  recognized.
- Secrets read from a file (`file:`) lose all trailing line breaks, not only one: a blank
  last line in a token file no longer breaks the authentication.

## [0.11.0] - 2026-12-15

### Added

- Workflows: processes in a subset of BPMN, as YAML or JSON files in `workflows.dir`, that
  combine the actions of dcdash (DNS records, DHCP reservations, switch ports, firewall
  aliases, NetBox sync, Proxmox guests) with gateways, timers, polling, retries, error
  handling, called workflows and compensation. Instances run as the user who started them,
  survive restarts and are audited. See `docs/workflows.md`.
- Workflows page: start a workflow with a form generated from its input schema, follow its
  instances, retry incidents and cancel instances. New permissions
  `workflow:<name>:definition:read`, `workflow:<name>:instance:operate` and
  `workflow:<name>:instance:admin`.
- `dcdash workflow validate` checks workflow files without a running dcdash; `--forms <dir>`
  also checks the form files.
- Configuration: `workflows` (directory, reload interval and the limits of the engine).
- Workflow forms ([ADR 0012](docs/adr/0012-workflow-forms.md)): a start event or a user task
  names a form file in `workflows.forms_dir`, shown with Vueform (MIT, bundled) in the
  dcdash theme with dark mode and checked again by dcdash with the same rules. Forms have
  text, selections, radio buttons, checkboxes, toggles, dates, hidden and static elements,
  labels in English and German, conditions and rules (also `mac`, `cidr`, `hostname`).
  Secret fields are kept encrypted.
- User tasks: a workflow waits for a form of the user who started it; **My open tasks** on
  the workflows page lists the waiting forms.
- Data sources for selections in forms, with the permissions of the user: Proxmox clusters,
  nodes, templates, storages and bridges; NetBox VLANs and prefixes; DNS providers and zones;
  DHCP servers and subnets; directories and groups; projects; switches and ports; firewalls
  and aliases. A selection that depends on another field loads its options again when that
  field changes. API: `GET /api/v1/form-sources/{source}`.
- Start forms replace the form generated from the input schema.
- Form editor for designers (`workflow:*:definition:read`): the form file in a code editor,
  checked while typing with the problems at their lines, next to the form with live data
  sources; checks entered values on the server. New, open a loaded form, download, copy.
- Workflow editor for designers (`workflow:*:definition:read`): the file in a code editor
  next to its diagram, checked while typing against the published schema and the checks of
  the loader. Buttons insert elements and triggers through dialogs with their properties
  (actions with their fields, forms, flows, ...); choosing an element in the diagram selects
  its text and opens its dialog. New, open a loaded workflow, download, copy; nothing is
  stored on the server. API: `POST /api/v1/workflow-editor/check`,
  `GET /api/v1/workflow-editor/catalog` and `GET /api/v1/workflow-editor/forms/{name}`.
  Uses CodeMirror 6 (MIT) and yaml (ISC).
- Buttons on pages: a workflow's `ui` entries put a button with label, icon and condition into
  named slots of the Proxmox, DNS, DHCP, NetBox, switch, firewall, directory and project
  pages; the button starts the workflow with the context of the page. API:
  `GET /api/v1/workflow-slots`, `POST /api/v1/workflow-buttons`.
- Shipped workflow `create-guest` with its form: creates a VM from a template or an ISO image
  or a container, with an optional second network device, DHCP reservation, DNS and PTR
  records and the start, and undoes its steps if one fails. The packages install it into
  `/etc/dcdash/workflows` and `/etc/dcdash/forms` as configuration files. Users need
  `workflow:create-guest:instance:operate`.
- Data sources `proxmox.isos` and `proxmox.ostemplates`.
- Workflow actions: `directory.group.create`, `directory.group.delete`,
  `directory.group.members`, `switch.vlan.create`, `switch.vlan.delete`, `netbox.tag.create`,
  `netbox.tag.delete`, `dns.record.find` and `proxmox.guest.get`. Creating a VLAN or tag that
  exists already is no error and isn't undone by compensation.
- Workflow diagram: the Workflows page has a page per workflow (**Definition**, with
  `workflow:<name>:definition:read`) with a read-only diagram and the file; the instance page
  shows the diagram with the state of every element. **List** shows the same as a table.
  API: `diagram` in `GET /api/v1/workflows/{name}` and `GET /api/v1/workflow-instances/{id}`.
- Example workflows with forms in `configs/examples` (in the packages in
  `/usr/share/doc/dcdash/examples`): `delete-guest` deletes a guest with its DNS records and
  DHCP reservations, `new-project` creates a directory group, a NetBox tag and a VLAN,
  `onboard-hardware` puts a device's switch port into the VLAN of its purpose and adds its
  reservation, DNS record and firewall alias entry.
- Workflows: `run_as` names the role that instances started by a trigger run as; their actor
  in the audit log is `workflow:<name>` with the source `system`. Such workflows can't have
  user tasks.
- Workflow schedules: `triggers` with a cron expression, a time zone and start variables
  start a workflow as its `run_as` role; a run is skipped while the last one runs unless
  `overlap: true`. The Workflows page shows the next and the last run.
- Workflow webhooks: `workflows.webhooks` configures endpoints `POST /api/v1/webhooks/<name>`
  whose requests are signed with an HMAC of the body (NetBox's `X-Hook-Signature` by
  default, also GitHub style). A trigger `webhook:` starts the workflow as its `run_as` role
  if its condition `when` holds, with the start variables mapped from `payload` and
  `headers`. Every request is audited (`webhook.receive`).
- Workflow events: a trigger `event:` starts the workflow when a matching successful audit
  entry is written (`dns.record.create`, or a prefix like `dns.*`), with a condition and
  start variables mapped from `event`. Events caused by a workflow name its instance;
  `workflows.max_event_depth` (default 3) limits chains of workflows started by events.
- API tokens: `root` creates tokens bound to a role and to workflows, on the new page
  **API tokens** or with `dcdash token create|list|revoke`. Scripts start those workflows
  with `POST /api/v1/workflows/{name}/start` and `Authorization: Bearer <token>`; the
  instances run as the token's role. Tokens are stored hashed, expire, can be revoked and
  every use is audited (`api_token.use`).

### Changed

- `create-guest` creates VMs without image that boot from the network, for PXE (source
  `empty` of `proxmox.guest.create`).
- Forms: the rule `vmid:<field>` checks a VM ID against the ranges of new guests of the
  cluster in the field and names them; `create-guest` uses it. New data source
  `proxmox.vmids`.
- Workflow pages: icons on Start, Definition and the editors. API tokens show checkboxes for
  their workflows.
- Workflow buttons in the toolbars and rows of pages (such as "Create" on the Proxmox page)
  are icon buttons as large as the buttons next to them; the label is their tooltip.
- All links back to a page (Proxmox guest and console, DNS zone, project, directories,
  firewalls, switches, workflows) are buttons with an arrow.
- A workflow in the new slot `proxmox.guest.delete` takes over the Delete button of a guest:
  red and enabled only for a stopped guest, it starts the workflow. The example
  `delete-guest` uses it.
- Forms: a multiselect keeps the chosen options in its list and names them instead of
  "1 option selected".
- Roles may have no groups: such a role is given to no user and is meant for `run_as`.
- Proxmox: "Create" on the page of a cluster starts the workflow `create-guest` instead of
  the creation wizard. The NetBox hints of the wizard (VLAN names, free addresses) are gone.
- Dependencies: lego 5.10.3, klauspost/compress 1.21.0, vue-i18n 11.5.1, vue-router 5.7.1,
  Vite 8.4.3, CodeMirror YAML 6.1.4; for development and tests Playwright 1.66, ESLint 10.17,
  oxlint 1.98, Prettier 3.10.3 and jsdom 31.3. TypeScript stays at 6.0; the major update to
  7.0 is left for a later release.

### Removed

- Proxmox: the creation wizard and its API, `POST /api/v1/proxmox/clusters/{cluster}/guests`
  and `GET /api/v1/proxmox/clusters/{cluster}/jobs/{id}`; use the workflow `create-guest` or
  the action `proxmox.guest.create`. The action's output has no `jobId` any more.

### Fixed

- Workflow editor: workflows with forms (such as `create-guest`) opened as a JSON bundle
  and were called invalid; `GET /api/v1/workflows/{name}` returns the workflow file.
- `create-guest` and `delete-guest`: the reverse zone of PTR records offers only reverse
  zones (new data source `dns.reversezones`), the zone of the forward record only forward
  zones (`dns.forwardzones`); also in `onboard-hardware`.
- Forms: rules of number fields refused every number in the browser, such as the VM ID 1002
  of `create-guest`.
- Proxmox: a refused VM ID or VLAN names the allowed ranges.
- Directories: a managed container that is a critical system object, such as `CN=Users`
  on Windows, wasn't offered as the container of new users and groups, so they couldn't be
  created there. The create dialogs now say so when no container is available.
- Documentation: the example condition of a NetBox webhook used `payload.model`, which
  NetBox 4.x doesn't send; it is `payload.object_type == "virtualization.virtualmachine"`.

## [0.10.0] - 2026-12-10

### Added

- bind9 and ACME `rfc2136`: `tsig_secret` can be the BIND key file of `tsig-keygen`,
  `ddns-confgen` or `rndc-confgen -a`, for example `"file:/etc/dcdash/rndc.key"`. The key name
  and algorithm come from the file, so `tsig_key` and `tsig_algorithm` can be left out.
- bind9: `rndc.key` (`"file:/path"`) and `sftp.private_key` configure the keys like all other
  secrets.
- Switches: the dependency graph can be shown in full screen and downloaded as a PNG image.

### Changed

- Switches: in the dependency graph, one toggle button shows or hides all devices, and
  "Switches only" / "Switches and devices" shows just the switches and the ports between them.
- dcdash refuses to start if a TSIG secret isn't base64, instead of failing on the first
  request with "illegal base64 data".
- Dependencies: lego 5.10.0, GoReleaser 2.20.6, jsdom 31.1.0, vue-i18n 11.4.28.

### Deprecated

- bind9: `rndc.key_file` and `sftp.private_key_file`. They still work; dcdash logs a warning
  with the replacement.

## [0.9.0] - 2026-12-10

### Added

- Backups: OpenPGP encryption of the switch and firewall backups before they are committed and
  pushed, per repository (`backups.<repository>.encrypt_to`). Unchanged configurations still
  make no commit; a backup that can't be encrypted is not stored. Encrypted backups download
  as `.asc` files.
- Administration: the "Backup keys" page manages the keyring: upload key files, search and add
  keys from a keyserver (`backups.keyserver`, default keys.openpgp.org), delete keys.
  Permissions `system:core:backupkeys:read` and `:write`.

### Changed

- Switches: the dependency tree is a graph (d3-hierarchy, SVG): switches, ports and devices
  from left to right, ports with many devices collapsed, redundant links dashed, zoom and
  move. The tables are still there as "List".
- Switches: the overview uses the full width, two rows per switch: the uplink (SFP) ports on
  the left, then up to 24 columns of the other ports.
- Dependencies: Go 1.27.5, Node.js 26.15.0, golang.org/x/crypto 0.61.0 (and other x/ modules),
  golangci-lint 2.16.0, GoReleaser 2.20.5, oxlint 1.97.0, Vite 8.4.2, vue-i18n 11.4.27.

## [0.8.0] - 2026-12-08

### Upgrade notes

- **NetBox token:** the dependency tree of the switches reads MAC addresses (`dcim.macaddress`)
  and IP addresses from NetBox; the token needs view permission on them (it usually has).
- **NetBox VMID field:** if `netbox.vmid_field` names a custom field whose filter logic is
  disabled, or that isn't assigned to virtual machines, dcdash now logs a warning and finds
  VMs by name (see [docs/netbox.md](docs/netbox.md)). Enable the filter logic of the field to
  find renamed VMs by their VMID.

### Added

- **Dependency tree of the switches** ([docs/switches.md](docs/switches.md#dependency-tree)):
  a button on the switch overview opens a tree of the switches, linked by their LLDP
  neighbors. Below each switch are the devices on its ports with MAC address, VLANs, IP
  addresses (ARP tables, LLDP, NetBox) and the NetBox device or VM. The root can be chosen,
  a filter finds devices.
- **Unsaved switch configuration:** an exclamation mark next to the UI and SSH buttons (on
  the switch pages and the home page) when the running configuration of a switch isn't saved.
  It is checked in the background (`GET /api/v1/switches/{switch}/config/state`), because the
  comparison takes seconds.
- **Send text to the Proxmox console:** a text box with a "Send" button types its text into
  the console of a VM (with a keyboard layout: US or German) or a container. Backslash escapes
  such as `\n`, `\t` and `\\` stand for special characters.
- **Templates on the NetBox page:** Proxmox templates are compared too and shown as
  "Template" instead of "Only in NetBox".

### Fixed

- The switch overview has gaps between the switches.
- Saving a switch configuration as the first request after dcdash started failed (HTTP 400).
- A NetBox VM lookup by VMID whose filter NetBox ignored matched all VMs of the cluster
  ("26 objects match"); dcdash now notices that and looks the VM up by name.

## [0.7.0] - 2026-12-07

### Upgrade notes

- **New rights in existing roles:** `operate` on a guest now also allows backing it up,
  `write` creating, rolling back and deleting snapshots, `console` browsing and downloading
  the files of its backups (they contain the content of its disks), and `admin` restoring and
  deleting its backups. Check roles with `console` or `admin` on many guests. The API token
  needs `Datastore.AllocateSpace` on the backup storages for backups (see
  [docs/proxmox.md](docs/proxmox.md#snapshots-and-backups)).

### Added

- **Tabs on the guest page:** Overview (details, usage, disks and network devices), Options,
  Configuration, Backups and Snapshots; the tab is kept in the address (`?tab=`).
- **Snapshots** ([docs/proxmox.md](docs/proxmox.md#snapshots-and-backups)): create (with the
  memory of a running VM), roll back and delete. The camera button in the list of guests and
  on the guest page creates one.
- **Backups:** the archive button backs a guest up to a backup storage (mode, notes,
  protection; older backups are never pruned). The Backups tab lists the guest's backups and
  restores one over the stopped guest or as a new guest, or deletes one. New option
  `proxmox.clusters[].backups.storages` limits the storages.
- **Files in backups on a Proxmox Backup Server:** browse the directories of a backup, download
  a file with a click, or download the ticked files and directories as tar.gz, tar.xz, tar or
  zip.

### Changed

- Library updates: lego 5.9.0, miekg/dns 1.1.74, x/crypto 0.60.0, modernc sqlite 1.64.0 and
  the npm packages within their major versions; Node 26.14.0. TypeScript stays at 6.0
  (vue-tsc doesn't support TypeScript 7 yet).

## [0.6.0] - 2026-12-04

### Upgrade notes

- **Project tags have no prefix any more:** the tag of the project `webshop` is `webshop` in
  Proxmox and NetBox, no longer `project-webshop`. dcdash renames the NetBox tags when it
  synchronizes them (the objects keep them) and still recognizes `project-<name>` on guests
  until their projects are changed. Every tag that names a project now counts as a project
  tag, so avoid project names that are used as other tags. A project can't be named like
  `netbox.tag`.
- **Backups reveal secrets:** roles with `switch:*:*:write` or `firewall:*:*:write` (or
  `<name>:*:write`) now also allow creating and downloading configuration backups, which
  contain the devices' secrets. Narrow such roles to the resources they need if that is not
  intended.

### Added

- **Backups of switches and firewalls** ([docs/backups.md](docs/backups.md)): the archive
  icon on the Switches and Firewalls overviews backs up all devices, the download icon on the
  details page backs up one device and downloads the file (Aruba CX running configuration,
  OPNsense `config.xml`). The backups are kept in git repositories in
  `<data_dir>/backups/switches` and `/firewalls`, one commit per backup, and are pushed over
  SSH with a deploy key and a pinned host key if `backups.*.remote` is set.
  `backups.schedule` backs up all devices daily. New permissions
  `switch:<switch>:backup:write` and `firewall:<firewall>:backup:write`, audit actions
  `switch.backup`, `firewall.backup` and `*.backup.download`, API endpoints
  `POST /api/v1/{switches,firewalls}/backup`, `POST` and `GET .../{name}/backup`. The OPNsense
  API user needs the privilege "Diagnostics: Configuration History" for backups.

### Changed

- **Projects:** tags without the `project-` prefix. The projects page no longer lists orphaned
  tags. `GET /api/v1/proxmox/clusters/{cluster}/resources` and the guest endpoint list the
  `projects` of each guest.

### Fixed

- **Documentation:** `docs/netbox.md` lists all object
  permissions of the NetBox token, including those for project tags (prefixes, IP ranges,
  VLANs, interfaces, tags) and the device comparison.

## [0.5.0] - 2026-11-26

### Changed

- **Messages:** a framed close button; error messages stay until closed.
- **Top bar:** no "Overview" entry ("dcdash" leads there); the modules in the order Projects,
  Directories, NetBox, Proxmox, DNS, DHCP, Firewalls, Switches; Audit log and Sessions on the
  right next to the documentation.
- **DNS page:** UI, SSH and RDP buttons next to the name of each server
  (`GET /api/v1/dns/providers` lists the `links`); one color for all DNS servers, the one of the
  overview tiles.
- **Tables** have the color of their system, every other row in a lighter shade.
- **DHCP page:** like the DNS page, all servers with their subnets and UI/SSH/RDP buttons
  (`GET /api/v1/dhcp/servers` lists the `links`); the server field filters, the lease search
  sits next to it at the top right. The leases button of a subnet replaces the "Leases of a
  subnet" field; reservations open per server.
- **NetBox page:** all clusters (the cluster field filters), refresh as an icon and "Compare
  DNS and DHCP" at the top right. The Proxmox nodes of each cluster and the switches are compared
  with their NetBox devices (`GET /api/v1/netbox/compare/nodes/{cluster}`, `/compare/switches`);
  "Update NetBox" sets the cluster, primary IP and serial number. The NetBox token needs to
  change devices for that.
- **Firewalls and Directories pages:** like the Switches page, an overview of all firewalls or
  domains (the field at the top right filters, refresh next to it); the name opens the
  details with the tabs. `GET /api/v1/directories` lists the `links`.
- **Switches page:** the switch filter, the device search and refresh on the line of the
  heading.

## [0.4.0] - 2026-11-24

### Upgrade notes

- **The configuration is a directory now:** `/etc/dcdash/config.d`, whose `*.yaml` files are
  merged in alphabetical order (sections key by key, lists joined, a value set differently in
  two files is an error). An upgraded installation keeps reading `/etc/dcdash/config.yaml`
  as long as it exists, with a warning; the package installs the example files into
  `/etc/dcdash/config.d` (the rpm restores a changed `config.yaml` that rpm saved as
  `.rpmsave`). Move your settings into the directory and delete `config.yaml`, see
  [docs/configuration.md](docs/configuration.md#upgrading-from-dcdash-03). `--config` and
  `DCDASH_CONFIG` accept a directory or, as before, a single file.

### Added

- **Configuration directory** with an example of one file per section, `00_server.yaml` to
  `80_switches.yaml`, including the `directories` section and the AD DNS provider that the
  0.3 example lacked. `dcdash config validate` and the start log list the files read; errors
  name the file and line.

### Changed

- **DNS page:** lists every provider with its zones and its own "Create zone" button instead
  of only the first one; the provider selection is an optional filter, and the zone search
  covers all shown providers.
- **Buttons:** the switch overview and the Proxmox node tiles have the same UI and SSH buttons
  as the overview page; the node tiles also show "Shell" as such a button. Node links come
  from the new `proxmox.clusters[].node_links` (with `{node}`) or from the endpoint named
  after the node. UI buttons open a new tab.
- **Overview:** every DNS tile has the color of bind9; the bottom line names the provider.
- **Switches page:** shows all switches instead of redirecting to the first one; the overview
  has no tabs, the selection only filters it, and the device search is on the same line.
  The switch name (larger now) opens the details page with the ports and VLANs. One refresh
  button at the top right replaces those of the panels.
- **Login page:** a top bar with the name, the version and the display settings; below it the
  login tile and, if a domain offers the self-service password change, a second tile with a
  button per domain that opens the password change with this domain preselected.

### Fixed

- **Security:** gorilla/websocket updated to the commit that fixes GO-2026-6278 (weak random
  mask keys of WebSocket client frames, used by the Proxmox console).
- **AD DNS:** if none of the DNS containers below `base_dn` exists or can be read, the tile and
  the DNS page show an error naming them instead of an empty zone list.
- **Directories:** `managed_ous` are compared as DNs: spaces after commas and a different case
  are allowed; entries that aren't DNs are rejected.
- **Overview:** the heading, the UI/SSH/RDP buttons and the status of a tile are on one line
  again.

## [0.3.0] - 2026-11-24

Active Directory and Samba: users, groups, AD-integrated DNS, a self-service password change
and the groups of projects.

### Added

- **Active Directory and Samba** (`directories`), without software on the domain controllers
  ([ADR 0010](docs/adr/0010-active-directory.md), [docs/directories.md](docs/directories.md)):
  - A Directories page:
    - users: create, change, disable and enable, unlock, reset passwords, delete;
    - groups: create, change, rename, delete, members.
  - Protection: built-in and privileged objects need `admin`; objects outside `managed_ous`
    are read-only.
  - Permissions `directory:<name>:user/<account>:...` and `group/<account>`.
  - An overview tile per domain.
- **Self-service password change** at `/password`, linked from the login page: users of a
  domain change their password without a dcdash login, also when it expired or must be
  changed. Unknown users and wrong passwords get the same answer; failures are rate-limited.
- **AD-integrated DNS:** DNS provider type `ad`.
  - Zones and records are read via LDAP; records are changed with GSS-TSIG signed updates.
  - Zones are created and deleted with `manage_zones`.
- **Project groups:** project files can name AD groups per directory; the project page shows
  them with their members.
- A Samba AD DC in the integration and end-to-end test environment.

### Fixed

- A test of certificate pinning failed for 1 in 256 random certificates.

### Changed

- Frontend dependencies updated (Dependabot): Vue 3.5.46, vue-i18n 11.4.23, vue-router
  5.5.1; for development and tests Playwright 1.65, vitest 5, jsdom 31, @types/node 26 (as
  Node 26 in `.node-version`), oxlint 1.94 and Prettier 3.10.

## [0.2.1] - 2026-11-23

A more compact, colored overview with links to the systems, icons on the buttons, and the
complete permission reference.

### Added

- **Links on the overview tiles:** optional settings `ui`, `ssh` and `rdp` for the LDAP
  directory, Proxmox clusters, DNS providers, DHCP servers, NetBox, switches and firewalls.
  The tile shows a button for each: the web interface, an `ssh://` link, and a Remote Desktop
  file (`.rdp`). The status API returns them as `links`.
- **Permission reference:** [docs/permissions.md](docs/permissions.md) lists every permission
  a role can contain, with example roles; a test keeps it in line with the code.
- **Dependabot** for the Go modules, the npm packages, the GitHub Actions and the container
  base image.
- A build check that the web interface loads nothing from other hosts.
- [NOTICE.md](NOTICE.md) with the third-party works that need attribution.
- **Overview checks:** a check that fails with an HTTP 4xx response, such as 408 from a Kea
  control agent, is repeated once after `status.retry_delay` (default 1 s) before the tile
  shows an error.

### Changed

- **Overview:** up to six tiles per row, in the colors of their systems (Proxmox, bind9,
  Cloudflare, Kea, NetBox, switches, OPNsense), instead of the group headings. The bottom line
  names the system. The status API returns the DNS provider type as `type`.
- **DNS:** the rows of zones and records have the color of the provider.
- **Icons instead of text** on many buttons (Font Awesome Free): power actions and console of
  VMs and containers, Ctrl+Alt+Del, refresh, search, add, edit, delete, show leases, and the
  firewall's restart, enable and disable. The text stays as tooltip and accessible name.
- The built-in documentation also shows the NetBox, project, switch, firewall and
  permission pages.

### Fixed

- Proxmox: `read` on `task/<node>/<id>` returned an empty response instead of the task.

## [0.2.0] - 2026-11-20

NetBox as the common data source, projects, and the network: Aruba CX switches and OPNsense
firewalls.

### Added

- **NetBox:** NetBox 4.2 or later as a common data source (`netbox` section). The creation
  wizard shows VLAN names and offers free addresses from the VLAN's prefixes. Creating,
  changing and deleting guests, DHCP reservations and DNS `A`/`AAAA` records are written back
  to NetBox; a failed write-back doesn't undo the change, it is shown and audited as
  `netbox.sync`. A NetBox page compares NetBox with Proxmox, Kea and DNS and updates NetBox
  on request (`netbox.apply`). Interfaces maintained by hand are found by name or MAC address and
  never deleted. Permissions `netbox:<name>:ipam:read` and
  `netbox:<name>:sync:read`/`write`.
- **Firewalls:** OPNsense firewalls in the `firewalls` section: version and gateways on the
  overview page; a Firewalls page with gateways and services (restart), WireGuard peers
  (enable, disable) and IPsec tunnels (restart), aliases and filter rules. Rule changes are
  applied with a savepoint and rolled back by OPNsense if they cut off dcdash. Permissions
  `firewall:<name>:system|wireguard/<peer>|ipsec/<connection>|alias/<name>|rule/<interface>:<action>`,
  audited as `firewall.*`.
  OPNsense 26.7 and later have no savepoints: there, a lockout guard keeps dcdash from
  changing the rules of the interface it reaches the firewall through, floating rules and rules
  on interface groups (`protected_interfaces` for more).
- **Switches:** Aruba CX switches (AOS-CX 10.x) in the `switches` section: inventory and
  health on the overview page; a Switches page with a compact overview of all switches like
  their front panels, the ports (state, VLANs, LLDP neighbors,
  PoE), port changes (enable, disable, description, access and trunk VLANs), VLAN management
  on one or several switches and a MAC address search across all switches. Every change is
  saved to the startup configuration and audited (`switch.port.update`, `switch.vlan.*`);
  with `netbox_device` it is written to NetBox, and ports show and change their projects.
  Permissions `switch:<name>:port/<port>:read|operate|write`, `switch:<name>:vlan/<id>:write`.
- **Projects:** projects are defined as YAML files in `/etc/dcdash/projects` (`projects`
  section) and mark their objects with the tag `project-<name>`, synchronized to NetBox.
  Guests (Proxmox tags, set in the wizard and on the guest page), DHCP reservations and DNS
  records (their NetBox addresses), VLANs, prefixes, IP addresses and ranges and switch ports
  are assigned to projects; a projects page and a page per project list all their objects.
  Permissions `project:<name>:objects:read`/`write`, audited as `project.assign`,
  `project.unassign` and `project.tags`.

### Changed

- **API:** deleting a DHCP reservation or a DNS record answers `200` with the NetBox result
  instead of `204` when the change is written to NetBox; responses of changes contain a
  `netbox` field.

## [0.1.2] - 2026-11-18

Polish of v0.1.0: changing virtual machines, LDAP failover, the built-in documentation and
fixes from the first deployment.

### Added

- **Changing VMs:** the page of a VM shows its options, disks and network devices. Users with
  `write` on the VM change options (for example memory, cores, boot order, guest agent), add,
  grow, detach, attach and delete disks, and add, change and remove network devices, within
  the limits of the cluster's `provisioning` section. Changes Proxmox can't apply to a running
  VM are shown as pending and can be discarded. Deleting a disk needs `admin` and the disk name.
  Audited as `proxmox.guest.configure`, `proxmox.disk.*` and `proxmox.network.*`.
- **Creation wizard:** up to 8 network devices per guest, each with bridge, VLAN, IP settings
  and a MAC address that is generated when the device is added. Optional steps add DHCPv4 and
  DHCPv6 reservations for the devices and A, AAAA and PTR records; the job adds them before
  the guest starts.
- **LDAP failover:** `auth.ldap.servers` lists several directory servers, each with an optional
  certificate fingerprint. dcdash fails over on network and TLS errors; the overview names
  servers that are not reachable.
- **Documentation menu:** the user documentation is built into the binary and shown in the
  web interface, with working links between the pages.

### Changed

- **Sessions** end after 8 hours without requests instead of 30 minutes
  (`auth.session.idle_timeout`). A tab in the background no longer logs the user out after half
  an hour. The end of a session is logged with its reason.
- **Layout:** the pages use more of wide screens, and action columns size to their buttons, so
  that they fit in one line in English and German (Proxmox guests, DNS zones and records, DHCP,
  sessions). The German "Usage" column says "RAM".
- **DHCP page:** the server selection is below the heading; the server status is shown on the
  overview page only.
- **API:** a create request takes `networks` (a list) instead of `network`; `network` still
  works.

## [0.1.1] - 2026-11-17

Creating and deleting virtual machines and containers in Proxmox VE.

### Added

- **Proxmox provisioning:** create virtual machines from templates (full or linked clones with
  cloud-init: user, password, SSH keys, IP settings, DNS) or from ISO images, and containers
  from container templates, in a wizard that shows the progress of each step. Delete stopped
  guests after typing their name, optionally removing them from backup jobs, replication and
  HA. A `provisioning` section per cluster limits storages, bridges, VLANs, templates, the ID
  range and the resources; creating and deleting need `admin` on the guest. Audited as
  `proxmox.guest.create` and `proxmox.guest.delete`.

## [0.1.0] - 2026-11-17

The first release: one web interface for Proxmox VE, DNS and DHCP, with directory login,
TOTP, roles and an audit log.

### Added

- **Server:** a single static binary with the web interface built in. HTTPS with
  certificates from files (reloaded when they change) or from an ACME CA such as Let's Encrypt
  or step-ca, an optional HTTP-to-HTTPS redirect, `/healthz` and `/readyz`, structured logging.
- **Login:** LDAP and Active Directory, including nested AD groups, with TLS verification or
  certificate pinning. A local break-glass account for emergencies. Sessions with idle and
  absolute timeouts, CSRF protection, lockout after failed attempts per user and per client
  address.
- **TOTP:** required per role (always for `root`), enrollment in the web interface, recovery
  codes, reset by an administrator or on the command line.
- **Roles and permissions:** roles mapped from directory groups, permissions of the form
  `module:instance:resource:action` with wildcards, an optional TOTP requirement per role.
- **Audit log:** every login and every change, searchable in the web interface, optionally
  also written to a file or to syslog.
- **Web interface:** English and German, light and dark mode, user preferences stored on the
  server, an overview with the state of all backends, administration of sessions and the
  audit log.
- **Proxmox VE:** several clusters with failover between endpoints, inventory of nodes,
  virtual machines and containers, power actions with task progress, the VNC console (noVNC),
  container terminals and node shells (xterm.js) through dcdash.
- **DNS:** Cloudflare and bind9 (dynamic updates with TSIG). Records of zones, creating,
  changing and deleting them with protection against concurrent changes. For bind9 also
  creating and deleting zones (rndc, SFTP, catalog zone).
- **DHCP:** Kea 3.0 DHCPv4 and DHCPv6 over the daemons' own control sockets: subnets with
  utilization, leases with search and deletion, reservations (changeable with a host
  database), HA pairs.
- **Monitoring:** optional Prometheus metrics (`/metrics`) with request, audit, certificate
  expiry and backend metrics.
- **Command line:** `serve`, `config validate`, `version`, `gen-key`, `hash-password`,
  `totp enroll`/`reset`, `reencrypt`.
- **Packages:** Linux binaries for amd64 and arm64, `.deb` and `.rpm` packages with a systemd
  unit, and a container image.

### Security

- A security review before the release, with fixes for DNS name validation, lockout under
  parallel requests, console and session handling. See
  [docs/security.md](https://github.com/joernott/dcdash/blob/v0.1.0/docs/security.md#security-review) for the results and the known
  limitations.

[Unreleased]: https://github.com/joernott/dcdash/compare/v0.12.1...HEAD
[0.12.1]: https://github.com/joernott/dcdash/releases/tag/v0.12.1
[0.12.0]: https://github.com/joernott/dcdash/releases/tag/v0.12.0
[0.11.0]: https://github.com/joernott/dcdash/releases/tag/v0.11.0
[0.10.0]: https://github.com/joernott/dcdash/releases/tag/v0.10.0
[0.9.0]: https://github.com/joernott/dcdash/releases/tag/v0.9.0
[0.8.0]: https://github.com/joernott/dcdash/releases/tag/v0.8.0
[0.7.0]: https://github.com/joernott/dcdash/releases/tag/v0.7.0
[0.6.0]: https://github.com/joernott/dcdash/releases/tag/v0.6.0
[0.5.0]: https://github.com/joernott/dcdash/releases/tag/v0.5.0
[0.4.0]: https://github.com/joernott/dcdash/releases/tag/v0.4.0
[0.3.0]: https://github.com/joernott/dcdash/releases/tag/v0.3.0
[0.2.1]: https://github.com/joernott/dcdash/releases/tag/v0.2.1
[0.2.0]: https://github.com/joernott/dcdash/releases/tag/v0.2.0
[0.1.2]: https://github.com/joernott/dcdash/releases/tag/v0.1.2
[0.1.1]: https://github.com/joernott/dcdash/releases/tag/v0.1.1
[0.1.0]: https://github.com/joernott/dcdash/releases/tag/v0.1.0
