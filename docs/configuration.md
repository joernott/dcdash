# Configuration reference

dcdash reads a directory of YAML files. The default is `/etc/dcdash/config.d`. Use `--config`
(`-c`) or the environment variable `DCDASH_CONFIG` to read another directory, or a single
file.

This page lists every key. The module documents explain the concepts behind them. For a
commented example of every section, see [configs/config.d](../configs/config.d); the
packages install it to `/etc/dcdash/config.d`.

## The configuration directory

dcdash reads every `*.yaml` file of the directory in alphabetical order and merges them into
one configuration. Hidden files, subdirectories and other extensions (`*.yaml.dpkg-old`,
`*.bak`, `README`) are ignored. The example splits the configuration by section:

| File | Sections |
|---|---|
| `00_server.yaml` | `server` |
| `01_auth.yaml` | `auth` |
| `02_audit.yaml` | `audit` |
| `03_security.yaml` | `security` |
| `04_roles.yaml` | `roles` |
| `05_log.yaml` | `log` |
| `06_metrics.yaml` | `metrics` |
| `07_global.yaml` | `status`, `data_dir` |
| `10_projects.yaml` | `projects` |
| `11_workflows.yaml` | `workflows` |
| `20_directories.yaml` | `directories` |
| `30_netbox.yaml` | `netbox` |
| `40_proxmox.yaml` | `proxmox` |
| `50_dns.yaml` | `dns` |
| `60_dhcp.yaml` | `dhcp` |
| `70_firewalls.yaml` | `firewalls` |
| `80_switches.yaml` | `switches` |
| `90_backups.yaml` | `backups` |

The names are only a convention: one file with everything works as well as one file per
switch. Merging follows three rules:

- **Sections are merged key by key**, at every level. A file may set `server.listen` while
  another sets `server.tls`.
- **Lists are joined** in file order. To add a switch, drop a file with a `switches:` list
  holding just that switch; to remove it, delete the file. The same works for `roles`,
  `directories`, `firewalls`, `proxmox.clusters`, `dns.providers` and `dhcp.servers`.
- **A value set in two files must be equal.** Otherwise dcdash stops with an error naming both
  files and lines, for example
  `log.level: set in 05_log.yaml (line 5) and in 90_debug.yaml (line 2)`. An empty value
  (`key:` with nothing after it) counts as not set.

```yaml
# /etc/dcdash/config.d/81_switch-sw42.yaml
switches:
  - name: sw42
    url: https://10.0.0.42
    username: dcdash
    password: "file:/etc/dcdash/switch-dcdash.password"
```

Errors in a single file, such as an unknown key, name the file and the line. The start log
and `dcdash config validate` list the files read.

### Upgrading from dcdash 0.3

dcdash 0.3 and earlier read the single file `/etc/dcdash/config.yaml`. As long as this file
exists, dcdash reads it instead of `/etc/dcdash/config.d` and logs a warning, so an upgraded
installation keeps working; the package also installs the example files into
`/etc/dcdash/config.d`. To switch to the directory:

1. Either move your settings into the example files, or move `config.yaml` into the
   directory (for example as `/etc/dcdash/config.d/00_dcdash.yaml`) and delete the example
   files for the sections it contains. Example files that only contain comments or empty
   lists (`switches: []`) don't conflict and can stay.
2. Run `dcdash --config /etc/dcdash/config.d config validate`.
3. Delete `/etc/dcdash/config.yaml` (keep a copy) and restart dcdash.

## General rules

**Unknown keys are rejected.** A typo such as `listn:` stops dcdash with an error instead of
being ignored. Keys that are left out get their default.

**Validation.** dcdash checks the whole configuration at startup and reports all problems at once.
Check it without starting the server:

```sh
dcdash config validate
dcdash --config /tmp/new-config.d config validate
```

The command also prints warnings. Warnings don't stop dcdash:

- A configuration file or a file referenced with `file:` is accessible by other users (any
  permission bit for "other" is set). Use `chmod 0640` or `0600`. This check is skipped on
  Windows.
- No login method is configured: neither `auth.ldap.url` nor `auth.ldap.servers` is set, and `auth.local.enabled` is false.
- `server.tls.mode` is `none`.

**Secrets.** Keys marked with type *secret* accept three forms:

| Form | Value |
|---|---|
| `"env:NAME"` | The value of the environment variable `NAME`. It's an error if the variable isn't set. |
| `"file:/path"` | The content of the file. All trailing line breaks (`\n` and `\r`) are removed. |
| anything else | The literal value. |

Prefer `file:` or `env:` so the configuration file can be shared without the secrets in it.
dcdash never prints secret values; logs and dumps show `********`.

The secret keys are: `server.tls.acme.eab.hmac_key`,
`server.tls.acme.dns.cloudflare.api_token`, `server.tls.acme.dns.cloudflare.zone_token`,
`server.tls.acme.dns.rfc2136.tsig_secret`, `auth.ldap.bind_password`,
`auth.local.password_hash`, `proxmox.clusters[].token_secret`,
`proxmox.clusters[].console.password`, `dns.providers[].cloudflare.api_token`,
`dns.providers[].bind.tsig_secret`, `dns.providers[].bind.rndc.key`,
`dns.providers[].bind.sftp.private_key`, `dhcp.servers[].password`, `metrics.token`,
`workflows.webhooks[].secret`,
`security.encryption_key` and `security.previous_encryption_keys[]`.

**Durations.** Keys of type *duration* use Go's duration syntax: a number with a unit `ns`,
`us`, `ms`, `s`, `m` or `h`, combinable as in `1h30m`. In addition, whole days are accepted
as `<n>d` (for example `365d`, up to 36500 days). Days can't be combined with other units:
`1d12h` is invalid, write `36h`. `0` means zero.

**TLS client settings.** Several modules connect to servers over TLS and share these keys,
shown below as `<prefix>.tls.*`:

| Key | Type | Default | Description |
|---|---|---|---|
| `<prefix>.tls.ca_file` | string | empty | PEM file with additional trusted root certificates. The system roots stay trusted. |
| `<prefix>.tls.server_name` | string | empty | Host name expected in the server certificate, if it differs from the one in the URL. |
| `<prefix>.tls.fingerprint` | string | empty | Pins the server certificate by its SHA-256 fingerprint (64 hex digits, colons allowed). The certificate is then accepted regardless of issuer and host name. |
| `<prefix>.tls.cert_file` | string | empty | Client certificate (PEM), for servers that require one. Set together with `key_file`. |
| `<prefix>.tls.key_file` | string | empty | Key of the client certificate (PEM). Set together with `cert_file`. |

**Links on the overview page.** Every entry that produces a tile on the overview page (the
LDAP directory, Proxmox clusters, DNS providers, DHCP servers, NetBox, switches and
firewalls) can name the system's own interfaces. The tile then shows a button for each one,
shown below as `<prefix>.*`:

| Key | Type | Default | Description |
|---|---|---|---|
| `<prefix>.ui` | string | empty | URL of the system's web interface, `https://...` or `http://...`, without user and password. |
| `<prefix>.ssh` | string | empty | `[user@]host[:port]` for an `ssh://` link, which opens the SSH client registered in the operating system. |
| `<prefix>.rdp` | string | empty | `host[:port]` for Remote Desktop: the button downloads a connection file (`.rdp`) that the Remote Desktop client opens. |

Example: `ui: https://pve1.example.com:8006`, `ssh: root@pve1.example.com`, `rdp: dc1.example.com`.

## server

The HTTP(S) listener. See [certificates.md](certificates.md) for TLS.

| Key | Type | Default | Description |
|---|---|---|---|
| `server.listen` | string | `:8443` | Address of the main listener, `host:port`. An empty host listens on all addresses. |
| `server.redirect_listen` | string | empty (off) | Optional plain HTTP listener, for example `:80`, that redirects every request to HTTPS. Not allowed with `server.tls.mode: none`. See [certificates.md](certificates.md#http-redirect-and-hsts). |
| `server.trusted_proxies` | list of strings | empty | Reverse proxies (IP addresses or CIDR ranges) whose `X-Forwarded-For` header determines the client IP address. Used for the audit log and the lockout. |
| `server.hsts_max_age` | duration | `4320h` (180 days) | `max-age` of the `Strict-Transport-Security` header on HTTPS responses. `0` disables the header. Must not be negative. |
| `server.read_header_timeout` | duration | `10s` | Time allowed to read the request headers. Must be positive. |
| `server.shutdown_timeout` | duration | `15s` | Time open requests get to finish when dcdash stops. Must be positive. |

### server.tls

| Key | Type | Default | Description |
|---|---|---|---|
| `server.tls.mode` | string | `files` | Where the certificate comes from: `files`, `acme` or `none` (plain HTTP, only for development or behind a TLS-terminating proxy). See [certificates.md](certificates.md). |
| `server.tls.cert_file` | string | empty | Certificate in PEM, optionally followed by the chain. Required for mode `files`. |
| `server.tls.key_file` | string | empty | Key of the certificate in PEM. Required for mode `files`. |
| `server.tls.reload_interval` | duration | `1m` | How often `cert_file` and `key_file` are checked for changes in mode `files`. `0` disables reloading. Must not be negative. |

### server.tls.acme

Used in mode `acme` only; validated only in that mode. See
[certificates.md](certificates.md#acme-mode-acme).

| Key | Type | Default | Description |
|---|---|---|---|
| `server.tls.acme.directory_url` | string | `https://acme-v02.api.letsencrypt.org/directory` | Directory URL of the ACME CA. Must be an `https` URL. |
| `server.tls.acme.email` | string | empty | Optional contact address of the ACME account. |
| `server.tls.acme.accept_tos` | bool | `false` | Accepts the terms of service of the CA. Must be `true`. |
| `server.tls.acme.domains` | list of strings | empty | Names in the certificate; the first one is the common name. Wildcards (`*.example.com`) are allowed. At least one is required. |
| `server.tls.acme.key_type` | string | `EC256` | Key type of the certificate: `EC256`, `EC384`, `RSA2048`, `RSA3072` or `RSA4096`. |
| `server.tls.acme.ca_file` | string | empty | Additional trusted root for the connection to the ACME server, for example the step-ca root. |
| `server.tls.acme.renew_before` | duration | `720h` (30 days) | How long before expiry the certificate is renewed. For short-lived certificates at most a third of the lifetime is used. Must be positive. See [certificates.md](certificates.md#renewal). |
| `server.tls.acme.eab.key_id` | string | empty | Key ID for external account binding, if the CA requires it. Set together with `hmac_key`. |
| `server.tls.acme.eab.hmac_key` | secret | empty | HMAC key for external account binding. Set together with `key_id`. |
| `server.tls.acme.dns.provider` | string | none | How the DNS-01 challenge record is published: `cloudflare` or `rfc2136`. Required. |
| `server.tls.acme.dns.cloudflare.api_token` | secret | empty | Cloudflare token with Zone:Read and DNS:Edit for the zones of all domains. Required for provider `cloudflare`. |
| `server.tls.acme.dns.cloudflare.zone_token` | secret | empty | Optional separate token with Zone:Read for the zone lookup. |
| `server.tls.acme.dns.rfc2136.nameserver` | string | empty | Primary name server that accepts updates, `host` or `host:port` (port 53 by default). Required for provider `rfc2136`. See [certificates.md](certificates.md#bind9-setup-for-rfc2136). |
| `server.tls.acme.dns.rfc2136.tsig_secret` | secret | empty | The BIND key file of the TSIG key (from `tsig-keygen`), or only its base64 secret. Required for provider `rfc2136`. |
| `server.tls.acme.dns.rfc2136.tsig_key` | string | from the key file | Name of the TSIG key. Required if `tsig_secret` is only the secret, or the key file has several keys. |
| `server.tls.acme.dns.rfc2136.tsig_algorithm` | string | from the key file, else `hmac-sha256` | `hmac-sha1`, `hmac-sha224`, `hmac-sha256`, `hmac-sha384` or `hmac-sha512`. Must match the key file. |
| `server.tls.acme.dns.resolvers` | list of strings | system resolvers | Resolvers (`host` or `host:port`) used to check that the challenge record is visible. See [certificates.md](certificates.md#dns-propagation-checks). |
| `server.tls.acme.dns.propagation_timeout` | duration | `0` (provider default) | How long to wait for the record to become visible. Must not be negative. |
| `server.tls.acme.dns.disable_authoritative_check` | bool | `false` | Skips querying the zone's authoritative name servers directly, for example when they can't be reached from dcdash. |

## auth

Login, sessions and lockout. See [security.md](security.md#authentication).

### auth.ldap

LDAP login is enabled when `auth.ldap.url` or `auth.ldap.servers` is set. The other `auth.ldap`
keys are validated only then. See [security.md](security.md#ldap).

| Key | Type | Default | Description |
|---|---|---|---|
| `auth.ldap.url` | string | empty (LDAP off) | `ldaps://host[:port]`, or `ldap://host[:port]` with `start_tls` or `insecure`. For several servers use `servers` instead. |
| `auth.ldap.servers` | list | empty | Several directory servers for failover, instead of `url`. Each entry has `url` (as above) and an optional `fingerprint`, which pins that server's certificate and overrides `tls.fingerprint` (Samba creates a different certificate on each domain controller). dcdash uses the server that worked last; if it can't be reached (network or TLS error), the next servers are tried in order. A wrong password never causes a failover. The overview page names servers that are not reachable. |
| `auth.ldap.ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `auth.ldap.start_tls` | bool | `false` | Upgrades an `ldap://` connection to TLS. Not possible with `ldaps://`. |
| `auth.ldap.insecure` | bool | `false` | Allows `ldap://` without StartTLS, which sends passwords in clear text. For tests only. |
| `auth.ldap.tls.*` | | | TLS client settings, see [General rules](#general-rules). |
| `auth.ldap.mode` | string | `ad` | Directory type: `ad` (Active Directory, Samba AD) or `generic` (for example OpenLDAP). Sets the defaults of the filters and attributes. |
| `auth.ldap.bind_dn` | string | empty | Service account used to search users and groups. Read access is enough. Required. |
| `auth.ldap.bind_password` | secret | empty | Password of the service account. Required. |
| `auth.ldap.base_dn` | string | empty | DN below which users are searched. Required. |
| `auth.ldap.user_filter` | string | depends on `mode` | Filter that finds the user. Must contain `{username}`, which is replaced by the escaped login name. |
| `auth.ldap.group_base_dn` | string | value of `base_dn` | DN below which groups are searched. |
| `auth.ldap.group_filter` | string | depends on `mode` | Mode `generic` only: finds the groups of a user. Must contain `{dn}` (the user's DN) or `{username}`. In mode `ad`, nested groups are resolved without a filter. |
| `auth.ldap.attributes.username` | string | `sAMAccountName` (ad), `uid` (generic) | Attribute with the user name. |
| `auth.ldap.attributes.display_name` | string | `displayName` (ad), `cn` (generic) | Attribute with the display name. |
| `auth.ldap.attributes.email` | string | `mail` | Attribute with the email address. |
| `auth.ldap.timeout` | duration | `10s` | Timeout for connecting and for each operation. Must be positive. |

Default filters:

| Mode | `user_filter` | `group_filter` |
|---|---|---|
| `ad` | `(&(objectCategory=person)(objectClass=user)(\|(sAMAccountName={username})(userPrincipalName={username})))` | empty (not used) |
| `generic` | `(&(objectClass=inetOrgPerson)(uid={username}))` | `(\|(&(objectClass=groupOfNames)(member={dn}))(&(objectClass=groupOfUniqueNames)(uniqueMember={dn}))(&(objectClass=posixGroup)(memberUid={username})))` |

### auth.session

See [security.md](security.md#sessions).

| Key | Type | Default | Description |
|---|---|---|---|
| `auth.session.lifetime` | duration | `8h` | Maximum duration of a session, regardless of activity. Must be positive. |
| `auth.session.idle_timeout` | duration | `8h` | Ends a session after this time without requests. Open dcdash pages poll only while they are visible, so a tab in the background counts as inactive. Must be positive and not longer than `lifetime`. |

### auth.lockout

Each policy locks its key for `duration` after `max_failures` failures within `window`. All
three values must be positive. See [security.md](security.md#lockout).

| Key | Type | Default | Description |
|---|---|---|---|
| `auth.lockout.user.max_failures` | int | `5` | Failed logins per user name before it's locked. |
| `auth.lockout.user.window` | duration | `15m` | Time in which the failures are counted. |
| `auth.lockout.user.duration` | duration | `15m` | How long the user name stays locked. |
| `auth.lockout.ip.max_failures` | int | `20` | Failed logins per client IP address (IPv6: per /64) before it's locked. |
| `auth.lockout.ip.window` | duration | `15m` | Time in which the failures are counted. |
| `auth.lockout.ip.duration` | duration | `15m` | How long the address stays locked. |
| `auth.lockout.totp.max_failures` | int | `5` | Wrong TOTP or recovery codes per user before the TOTP step is locked. |
| `auth.lockout.totp.window` | duration | `15m` | Time in which the failures are counted. |
| `auth.lockout.totp.duration` | duration | `15m` | How long the TOTP step stays locked. |

### auth.local

The break-glass account for when the directory is unavailable. It always requires TOTP and
holds the `root` role. See [security.md](security.md#break-glass-account).

| Key | Type | Default | Description |
|---|---|---|---|
| `auth.local.enabled` | bool | `false` | Enables the account. |
| `auth.local.username` | string | empty | Name of the account. Logins with this name never reach the directory. Required when enabled. |
| `auth.local.password_hash` | secret | empty | argon2id hash from `dcdash hash-password`. Required when enabled; must start with `$argon2id$`. |

### auth.root_group and auth.totp

| Key | Type | Default | Description |
|---|---|---|---|
| `auth.root_group` | string | `dashroot` | Directory group (CN or DN) whose members hold the built-in `root` role. An empty value means `dashroot`. See [security.md](security.md#the-root-role). |
| `auth.totp.issuer` | string | `dcdash` | Name shown in authenticator apps. Required; must not contain `:`. See [security.md](security.md#totp). |

## roles

A list of roles that map directory groups to permissions. Default: empty (only the built-in
`root` role exists). See [security.md](security.md#roles-and-permissions); all permissions are
listed in [permissions.md](permissions.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `roles[].name` | string | none | Unique name: lower-case letters, digits, `-` and `_`, at most 64 characters, starting with a letter or digit. `root` is reserved. Required. |
| `roles[].groups` | list of strings | none | Directory groups by CN (`dcdash-dns`) or DN (anything containing `=`). Compared without regard to case. None empty. A role without groups is given to no user; workflows started by a trigger run as one (`run_as`, see [workflows.md](workflows.md#service-identity)). |
| `roles[].require_totp` | bool | `true` | Members must use TOTP. A user needs TOTP if any of their roles requires it. |
| `roles[].permissions` | list of strings | empty | Permissions as `module:instance:resource:action`, for example `dns:cloudflare-prod:*:write`. See [security.md](security.md#permission-format). |

## audit

The audit log. Entries are always stored in the database; the file and syslog are optional
additional outputs. See [security.md](security.md#audit-log).

| Key | Type | Default | Description |
|---|---|---|---|
| `audit.retention` | duration | `0` (keep forever) | Deletes database entries older than this. Must not be negative. |
| `audit.file` | string | empty (off) | Appends every entry as a JSON line to this file. Must be an absolute path. |
| `audit.syslog.enabled` | bool | `false` | Sends every entry to syslog (facility `authpriv`). The other syslog keys are validated only when enabled. |
| `audit.syslog.network` | string | empty | Empty for the local syslog daemon, or `udp`, `tcp` or `unix`. |
| `audit.syslog.address` | string | empty | `host:port` of the syslog server, or a socket path for `unix`. Set together with `network`; both empty means the local daemon. |
| `audit.syslog.tag` | string | `dcdash` | Syslog tag. |

## proxmox

Proxmox VE clusters. Default: no clusters. See [proxmox.md](proxmox.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `proxmox.clusters[].name` | string | none | Unique name, used in the UI and in permissions (`proxmox:<name>:...`). Lower-case letters, digits, `.`, `-` and `_`, at most 64 characters, starting with a letter or digit. Required. |
| `proxmox.clusters[].ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `proxmox.clusters[].node_links.ui`, `.ssh` | string | from the endpoints | UI and SSH buttons on the node tiles of the Proxmox page; `{node}` is replaced by the node name, for example `https://{node}.example.com:8006` and `root@{node}.example.com`. Without it, a node gets the links of the endpoint whose host is the node name or starts with `<node>.` (`https://<host>:<port>`, `root@<host>`). |
| `proxmox.clusters[].endpoints[].url` | string | none | API URL of a node, `https://host[:port]` without a path. At least one endpoint is required. Endpoints are tried in order; see [proxmox.md](proxmox.md#failover). |
| `proxmox.clusters[].endpoints[].fingerprint` | string | empty | Pins this node's certificate (SHA-256). Overrides `tls.fingerprint` of the cluster. |
| `proxmox.clusters[].tls.*` | | | TLS client settings for all endpoints, see [General rules](#general-rules). Typically `ca_file` with the cluster CA. See [proxmox.md](proxmox.md#certificates). |
| `proxmox.clusters[].token_id` | string | none | API token, `user@realm!tokenname`. Required. See [proxmox.md](proxmox.md#create-the-api-token). |
| `proxmox.clusters[].token_secret` | secret | none | Secret of the API token. Required. |
| `proxmox.clusters[].timeout` | duration | `15s` | Timeout of a single API request. `0` uses the default. Must not be negative. |
| `proxmox.clusters[].console.username` | string | empty | Optional Proxmox user (`user@realm`) for container terminals and node shells, which don't accept API tokens. Empty: only VNC consoles. See [proxmox.md](proxmox.md#consoles). |
| `proxmox.clusters[].console.password` | secret | empty | Password of the console user. Required with `console.username`. |

### proxmox.clusters[].provisioning

Allows creating and deleting virtual machines and containers in the cluster, and limits what
users may create. Without this section (or without `storages`), creating and deleting is off.
See [proxmox.md](proxmox.md#creating-and-deleting-guests).

| Key | Type | Default | Description |
|---|---|---|---|
| `storages` | list of strings | none | Storages for VM disks and container root file systems. Required for provisioning. |
| `image_storages` | list of strings | `storages` | Storages that hold ISO images and container templates. |
| `bridges` | list of strings | none | Bridges or SDN VNets for the network device. Required when the section is set. |
| `vlans` | ranges | empty | Allowed VLAN tags, e.g. `["100-199", 300]`, between 1 and 4094. Empty: untagged only. |
| `vmids` | ranges | empty | IDs for new guests, e.g. `["5000-5999"]`, between 100 and 999999999. Without a requested ID, dcdash takes the lowest free one the user may create. Empty: any ID, by default the next free ID of Proxmox. |
| `templates` | ranges | empty | VM IDs of the templates that may be cloned. Empty: all templates. Users also need `read` on a template. |
| `pool` | string | empty | Proxmox pool new guests are added to. |
| `limits.cores` | integer | `16` | Maximum CPU cores of a new guest (at most 512). |
| `limits.memory` | size | `64G` | Maximum memory. |
| `limits.disk` | size | `1024G` | Maximum disk size. |
| `defaults.cores` | integer | `2` | Start value returned by `GET .../provisioning`; at most `limits.cores`. The form of `create-guest` has its own start values. |
| `defaults.memory` | size | `2G` | Start value for the memory (at least `16M`). |
| `defaults.disk` | size | `32G` | Start value for the disk (at least `1G`). |
| `defaults.storage` | string | first of `storages` | Preselected storage; must be in `storages`. |
| `defaults.bridge` | string | first of `bridges` | Preselected bridge; must be in `bridges`. |

*Ranges* are lists of numbers and ranges `"<from>-<to>"`. *Sizes* are a number with a binary
unit `K`, `M`, `G` or `T` (also `MiB`, `GiB`): `512M`, `32G`.

### proxmox.clusters[].backups

Backups of guests (see [proxmox.md](proxmox.md#snapshots-and-backups)).

| Key | Type | Default | Description |
|---|---|---|---|
| `storages` | list of strings | all | Backup storages that are listed and offered for new backups. Empty: all active storages of the guest's node with the content `backup`. |

## dns

DNS providers: Cloudflare accounts, bind9 primaries and the DNS of Active Directory domains.
Default: no providers. See
[dns.md](dns.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `dns.providers[].name` | string | none | Unique name, used in the UI and in permissions (`dns:<name>:...`). Same rules as `proxmox.clusters[].name`. Required. |
| `dns.providers[].ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `dns.providers[].type` | string | none | `cloudflare`, `bind` or `ad`. Required. Only the section of that type is validated. |
| `dns.providers[].timeout` | duration | `15s` | Timeout of a single request to the backend. `0` uses the default. Must not be negative. |

### Type cloudflare

See [dns.md](dns.md#cloudflare).

| Key | Type | Default | Description |
|---|---|---|---|
| `dns.providers[].cloudflare.api_token` | secret | none | API token with Zone:Read and DNS:Edit; Zone:Edit to create and delete zones. Use a different token than for ACME. Required. |
| `dns.providers[].cloudflare.account_id` | string | empty | Account ID, needed only to create zones. |
| `dns.providers[].cloudflare.base_url` | string | empty | Overrides the API URL. For tests only; must be an `http` or `https` URL. |

### Type bind

Records are read with AXFR and changed with RFC 2136 updates, both signed with the TSIG key.
See [dns.md](dns.md#bind9).

| Key | Type | Default | Description |
|---|---|---|---|
| `dns.providers[].bind.nameserver` | string | none | The primary, `host` or `host:port` (port 53 by default). Required. |
| `dns.providers[].bind.tsig_secret` | secret | none | The BIND key file of the TSIG key (for example `file:/etc/dcdash/dcdash.key` from `tsig-keygen`), or only its base64 secret. Required. See [dns.md](dns.md#tsig-key-and-zone-settings). |
| `dns.providers[].bind.tsig_key` | string | from the key file | Name of the TSIG key. Required if `tsig_secret` is only the secret, or the key file has several keys. |
| `dns.providers[].bind.tsig_algorithm` | string | from the key file, else `hmac-sha256` | `hmac-sha1`, `hmac-sha224`, `hmac-sha256`, `hmac-sha384` or `hmac-sha512`. Must match the key file. |
| `dns.providers[].bind.zones` | list of strings | empty | Zones to manage in addition to those in the catalog zone, for example zones from `named.conf`. `zones` or `catalog_zone` is required. |
| `dns.providers[].bind.catalog_zone` | string | empty | Catalog zone (RFC 9432) that lists the zones of the primary. dcdash adds and removes the zones it creates or deletes. See [dns.md](dns.md#catalog-zone). |
| `dns.providers[].bind.rndc.binary` | string | empty (rndc off) | Absolute path of `rndc`, used for server status and to add and delete zones. See [dns.md](dns.md#rndc). |
| `dns.providers[].bind.rndc.server` | string | empty | Address of the rndc control channel. Required when `rndc.binary` is set. |
| `dns.providers[].bind.rndc.port` | int | `953` | Port of the rndc control channel (1 to 65535). |
| `dns.providers[].bind.rndc.key` | secret | empty | The rndc key file, as `file:/path`, because `rndc -k` reads the file. Required when `rndc.binary` is set. |
| `dns.providers[].bind.rndc.key_file` | string | empty | Deprecated: path of the rndc key file. Use `key: "file:/path"`. |
| `dns.providers[].bind.sftp.address` | string | empty (SFTP off) | SSH server of the primary, `host[:port]` (port 22 by default), used to upload and remove zone files. See [dns.md](dns.md#sftp-user-for-zone-files). |
| `dns.providers[].bind.sftp.user` | string | empty | SFTP user. Required when `sftp.address` is set. |
| `dns.providers[].bind.sftp.private_key` | secret | empty | SSH private key of dcdash for this primary, usually `file:/path`. Required when `sftp.address` is set. |
| `dns.providers[].bind.sftp.private_key_file` | string | empty | Deprecated: path of the private key. Use `private_key: "file:/path"`. |
| `dns.providers[].bind.sftp.host_key` | string | empty | Pins the server's host key, for example `ssh-ed25519 AAAA...`. Exactly one of `host_key` and `known_hosts_file` is required when `sftp.address` is set. |
| `dns.providers[].bind.sftp.known_hosts_file` | string | empty | `known_hosts` file with the server's host key. |
| `dns.providers[].bind.sftp.zone_dir` | string | empty | Zone directory as seen over SFTP (for example inside a chroot). Must be an absolute path when `sftp.address` is set. |
| `dns.providers[].bind.new_zones.file_dir` | string | empty (zone creation off) | Zone directory as seen by `named`, an absolute path. Setting it enables zone creation and requires `rndc`, `sftp`, `catalog_zone`, `soa.mname`, `soa.rname` and `nameservers`. See [dns.md](dns.md#zones-created-by-dcdash). |
| `dns.providers[].bind.new_zones.options` | string | updates and transfers for the TSIG key | Zone options for `rndc addzone`, without `type` and `file`. Must be a single line. |
| `dns.providers[].bind.new_zones.ttl` | duration | `1h` | TTL of the SOA and NS records of a new zone. |
| `dns.providers[].bind.new_zones.soa.mname` | string | empty | Primary name server in the SOA record. |
| `dns.providers[].bind.new_zones.soa.rname` | string | empty | Contact mailbox in domain form, for example `hostmaster.example.com`. |
| `dns.providers[].bind.new_zones.soa.refresh` | duration | `1h` | SOA refresh. |
| `dns.providers[].bind.new_zones.soa.retry` | duration | `15m` | SOA retry. |
| `dns.providers[].bind.new_zones.soa.expire` | duration | `336h` (14 days) | SOA expire. |
| `dns.providers[].bind.new_zones.soa.minimum` | duration | `5m` | SOA minimum (negative caching TTL). |
| `dns.providers[].bind.new_zones.nameservers` | list of strings | empty | NS records of a new zone. At least one when `file_dir` is set. |

The default of `new_zones.options` is
`update-policy { grant <tsig_key>. zonesub ANY; }; allow-transfer { key <tsig_key>.; };`.

### Type ad

The AD-integrated DNS of a domain in [`directories`](#directories). See
[dns.md](dns.md#active-directory).

| Key | Type | Default | Description |
|---|---|---|---|
| `dns.providers[].ad.directory` | string | none | Name of the directory (`directories[].name`) whose service account and Kerberos settings dcdash uses. Required. |
| `dns.providers[].ad.server` | string | none | Host name of a domain controller running DNS. dcdash sends updates to it on port 53; Kerberos needs the name (`DNS/<server>`), not an address. Required. |
| `dns.providers[].ad.resolver` | string | empty | DNS server (`IP[:port]`, usually the domain controller) that resolves `server`, if dcdash's host doesn't use the AD DNS. Empty: the system resolver. |
| `dns.providers[].ad.manage_zones` | bool | `false` | Allows creating and deleting zones. Verified on Samba only, see [ADR 0010](adr/0010-active-directory.md#windows). |

## dhcp

Kea 3.x DHCP servers, each `kea-dhcp4` or `kea-dhcp6` daemon reached over its own control
socket. Default: no servers. See [dhcp.md](dhcp.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `dhcp.servers[].name` | string | none | Unique name, used in the UI and in permissions (`dhcp:<name>:...`). Same rules as `proxmox.clusters[].name`. Required. |
| `dhcp.servers[].ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `dhcp.servers[].family` | string | none | `v4` (kea-dhcp4) or `v6` (kea-dhcp6). Required. |
| `dhcp.servers[].url` | string | none | URL of the control socket, `https://host[:port]` without a path. Required. See [dhcp.md](dhcp.md#control-socket). |
| `dhcp.servers[].insecure` | bool | `false` | Allows an `http://` URL, which sends the password in clear text. For tests only. |
| `dhcp.servers[].tls.*` | | | TLS client settings, see [General rules](#general-rules). `cert_file` and `key_file` are for Kea's `cert-required`. |
| `dhcp.servers[].username` | string | none | User for Kea's basic authentication. Required. |
| `dhcp.servers[].password` | secret | none | Password for Kea's basic authentication. Required. |
| `dhcp.servers[].timeout` | duration | `15s` | Timeout of a single command. `0` uses the default. Must not be negative. |
| `dhcp.servers[].ha_group` | string | empty (standalone) | Groups the servers of a Kea HA pair. Same naming rules as `name`; all servers of a group must have the same `family`. See [dhcp.md](dhcp.md#ha-pairs). |

## netbox

NetBox as a common data source with write-back. Disabled without `url`. See
[netbox.md](netbox.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `netbox.name` | string | `netbox` | Name in the UI and in permissions (`netbox:<name>:...`). Same rules as `proxmox.clusters[].name`. |
| `netbox.url` | string | empty (disabled) | URL of NetBox without `/api`, `https://host[:port][/path]`. |
| `netbox.ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `netbox.insecure` | bool | `false` | Allows an `http://` URL, which sends the token in clear text. For tests only. |
| `netbox.tls.*` | | | TLS client settings, see [General rules](#general-rules). |
| `netbox.token` | secret | none | API token: a v2 token `nbt_<key>.<token>` (sent as `Bearer`) or a v1 token (sent as `Token`). Required. |
| `netbox.timeout` | duration | `15s` | Timeout of a single request. Must not be negative. |
| `netbox.write_back` | bool | `true` | Writes changes made in dcdash to NetBox. `false` only reads. |
| `netbox.tag` | string | `dcdash` | Slug of the tag on the objects dcdash creates. It must exist in NetBox. |
| `netbox.on_delete` | string | `tagged` | When a guest is deleted: `tagged` deletes NetBox VMs with the tag and sets the others to `decommissioning`, `delete` always deletes, `decommission` never deletes. |
| `netbox.vmid_field` | string | empty | Name of an integer custom field of virtual machines with the Proxmox VMID. Without it, VMs are found by name. |
| `netbox.clusters` | map | empty | Proxmox cluster name (`proxmox.clusters[].name`) to NetBox cluster name. Guests of other clusters are not written to NetBox. |
| `netbox.vlan_group`, `netbox.site` | string | empty | Slugs that restrict the VLAN lookup by VLAN ID. |
| `netbox.vrf` | string | empty (global table) | Name of the VRF of the IP addresses and prefixes. |

## switches

Aruba CX switches, reached over their REST API. Default: no switches. See
[switches.md](switches.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `switches[].name` | string | none | Unique name, used in the UI and in permissions (`switch:<name>:...`). Same rules as `proxmox.clusters[].name`. Required. |
| `switches[].ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `switches[].type` | string | `aoscx` | Type of the switch API. Only `aoscx` (Aruba CX, AOS-CX 10.x) so far. |
| `switches[].url` | string | none | URL of the switch, `https://host[:port]` without a path. Required. |
| `switches[].insecure` | bool | `false` | Allows an `http://` URL, which sends the password in clear text. For tests only. |
| `switches[].tls.*` | | | TLS client settings, see [General rules](#general-rules). The factory certificates are self-signed: use `fingerprint`, see [switches.md](switches.md#certificate). |
| `switches[].username` | string | none | Switch account. The role `administrators` allows changes, `operators` only reading. Required. |
| `switches[].password` | secret | none | Password of the account. Required. |
| `switches[].api_version` | string | empty (newest) | REST API version, for example `v10.08`. Empty uses the newest version the switch offers. |
| `switches[].netbox_device` | string | empty | Name of the switch's device in NetBox. With it and `netbox`, port and VLAN changes are written to NetBox and ports show their projects. See [switches.md](switches.md#netbox). |
| `switches[].timeout` | duration | `20s` | Timeout of a single request. `0` uses the default. Must not be negative. |

## firewalls

OPNsense firewalls, reached over their REST API. Default: no firewalls. See
[firewalls.md](firewalls.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `firewalls[].name` | string | none | Unique name, used in the UI and in permissions (`firewall:<name>:...`). Same rules as `proxmox.clusters[].name`. Required. |
| `firewalls[].ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `firewalls[].type` | string | `opnsense` | Type of the firewall API. Only `opnsense` so far. |
| `firewalls[].url` | string | none | URL of the web interface, `https://host[:port]` without a path. Required. |
| `firewalls[].insecure` | bool | `false` | Allows an `http://` URL, which sends the API secret in clear text. For tests only. |
| `firewalls[].tls.*` | | | TLS client settings, see [General rules](#general-rules). The default certificate is self-signed: use `fingerprint`, see [firewalls.md](firewalls.md#certificate). |
| `firewalls[].api_key` | string | none | API key of the dcdash user in OPNsense. Required. |
| `firewalls[].api_secret` | secret | none | API secret of the key. Required. |
| `firewalls[].timeout` | duration | `30s` | Timeout of a single request. `0` uses the default. Must not be negative. |
| `firewalls[].protected_interfaces` | list of strings | none | Interface keys (`lan`, `opt1`, ...) whose rules dcdash doesn't change on a firewall without savepoints (OPNsense 26.7 and later), in addition to the interface it detects itself. Needed if dcdash reaches the firewall through a proxy or NAT. See [firewalls.md](firewalls.md#lockout-guard). |

## backups

Backups of the switch and firewall configurations in git repositories below
`<data_dir>/backups`. Default: local repositories only, backups only on request. See
[backups.md](backups.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `backups.schedule` | string | empty | Daily time of the backup of all switches and firewalls, `"HH:MM"` in the local time of the host. Empty: only on request. |
| `backups.switches.remote`, `backups.firewalls.remote` | string | empty | Upstream repository, `ssh://user@host[:port]/path` or `user@host:path` (port 22). Empty: the repository stays on this host. Only SSH. |
| `backups.switches.branch`, `backups.firewalls.branch` | string | `main` | Branch that is pushed. |
| `backups.switches.ssh_key`, `backups.firewalls.ssh_key` | secret | none | Private SSH key (OpenSSH or PEM format, without passphrase) of the deploy key, usually `file:/etc/dcdash/...`. Required with a remote. |
| `backups.switches.known_hosts`, `backups.firewalls.known_hosts` | string | none | Path of a `known_hosts` file with the host key of the git server. Required with a remote. |
| `backups.switches.encrypt_to`, `backups.firewalls.encrypt_to` | list of strings | empty | Fingerprints of the OpenPGP keys the backups of the repository are encrypted to (40 or 64 hex digits; spaces, colons and `0x` are allowed). The keys must be in the keyring of dcdash, see [Encryption](backups.md#encryption). Empty: the backups are stored in plain text. |
| `backups.keyserver` | string | `https://keys.openpgp.org` | Keyserver (HKPS) the keyring page searches, `https://host` or `hkps://host`. `none` turns the search off; uploading key files still works. |
| `backups.keyserver_tls` | TLS client | none | TLS to the keyserver, for example `ca_file` for a keyserver with a private CA; the same keys as `<prefix>.tls` in [General rules](#general-rules). |

## directories

Active Directory domains (Windows or Samba) whose users and groups dcdash manages, and whose
users can change their password on the self-service page. Default: none. They are
independent of the login directory [`auth.ldap`](#authldap), even if it points to one of
them: dcdash never checks a login against `directories`. See
[ADR 0010](adr/0010-active-directory.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `directories[].name` | string | none | Unique name, used in the UI, in permissions (`directory:<name>:...`) and in project files. Same rules as `proxmox.clusters[].name`. Required. |
| `directories[].ui`, `.ssh`, `.rdp` | string | empty | Buttons on the overview tile, see [Links on the overview page](#general-rules). |
| `directories[].type` | string | none | `samba` or `windows`. Required. |
| `directories[].domain` | string | none | DNS name of the domain, for example `ad.example.com`. Required. |
| `directories[].servers[].url` | string | none | Domain controllers, tried in order. Only `ldaps://host[:port]`: setting passwords needs an encrypted connection. At least one is required. |
| `directories[].servers[].fingerprint` | string | empty | Pins this server's certificate (SHA-256), for example Samba's self-signed one, which differs per domain controller. |
| `directories[].tls.*` | | | TLS client settings, see [General rules](#general-rules). |
| `directories[].bind_dn` | string | none | Service account dcdash manages the domain with, as DN or user principal name (`svc-dcdash@ad.example.com`). Required. It needs delegated rights on the managed containers, see [directories.md](directories.md). |
| `directories[].bind_password` | secret | none | Password of the service account. Required. |
| `directories[].base_dn` | string | from `domain` | DN of the domain, `DC=ad,DC=example,DC=com`. |
| `directories[].managed_ous` | list of DNs | `base_dn` | Containers in which dcdash may create, change and delete users and groups, including their sub-containers. Each must be a DN below `base_dn`; case and spaces after commas don't matter. Users and groups elsewhere are shown "read-only", whatever the permissions. Note that the default containers for users and groups are `CN=Users,...`, not `OU=Users,...`. |
| `directories[].protected_users`, `.protected_groups` | list of strings | none | `sAMAccountName`s that can only be changed with the `admin` action, in addition to the built-in accounts and groups. |
| `directories[].kerberos.realm` | string | `domain` in upper case | Kerberos realm, used for signed DNS updates. |
| `directories[].kerberos.kdcs` | list of strings | the hosts of `servers`, port 88 | KDCs as `host[:port]`. |
| `directories[].self_service` | bool | `true` | Offers the domain on the self-service password page. |
| `directories[].timeout` | duration | `10s` | Timeout for connecting and for each operation. `0` uses the default. Must not be negative. |

## projects

Projects group objects with a tag, the project name. See [projects.md](projects.md).

| Key | Type | Default | Description |
|---|---|---|---|
| `projects.dir` | string | `/etc/dcdash/projects` | Directory with one file `<name>.yaml` per project. A missing directory means no projects. |
| `projects.reload_interval` | duration | `1m` | How often the directory is read again. `0` reads it only at startup. Must not be negative. |

## workflows

Workflows are processes that combine the actions of dcdash, defined in files. The file
format, the elements and the actions are described in [workflows.md](workflows.md), the design
in [ADR 0011](adr/0011-workflow-engine.md) and [ADR 0012](adr/0012-workflow-forms.md) (forms).
Secret start variables and secret form fields are encrypted with `security.encryption_key`.

| Key | Type | Default | Description |
|---|---|---|---|
| `workflows.dir` | string | `/etc/dcdash/workflows` | Directory with one file `<name>.yaml` or `<name>.json` per workflow. A missing directory means no workflows. Invalid files are skipped and shown on the overview page; `dcdash workflow validate` checks them. |
| `workflows.forms_dir` | string | `/etc/dcdash/forms` | Directory with one file `<name>.yaml` or `<name>.json` per form of a start event or user task. A missing directory means no forms; workflows that use one are invalid. |
| `workflows.reload_interval` | duration | `1m` | How often the directories of workflows and forms are read again. `0` reads them only at startup. Must not be negative. Running workflows keep the version (with its forms) they started with. |
| `workflows.max_instances` | int | `200` | Instances that haven't ended (running, waiting or with an incident), in total; starting another one is refused. |
| `workflows.max_instances_per_user` | int | `10` | The same per user who started them; at most `max_instances`. |
| `workflows.max_steps` | int | `1000` | Elements an instance may enter, against endless loops; then the instance gets an incident. At least `10`. |
| `workflows.max_lifetime` | duration | `720h` (30 days) | How long an instance may run; then it gets an incident, and a retry allows the same time again. At least `1h`. |
| `workflows.retention` | duration | `2160h` (90 days) | How long ended instances and their history are kept; the audit log keeps its own entries. At least `24h`. |
| `workflows.max_event_depth` | int | `3` | The longest chain of workflows started by events of other workflows (see [workflows.md](workflows.md#events)); then no further instance starts. `1` to `10`. |
| `workflows.webhooks[].name` | string | | The webhook's URL is `POST /api/v1/webhooks/<name>`; workflow triggers name it (see [workflows.md](workflows.md#webhooks)). Lower case letters, digits, `-` and `_`; unique. |
| `workflows.webhooks[].secret` | secret | | The key of the HMAC that signs the body; at least 16 characters. The same secret is configured in the sending system. |
| `workflows.webhooks[].header` | string | `X-Hook-Signature` | The header with the signature. |
| `workflows.webhooks[].algorithm` | string | `sha512` | The hash of the HMAC: `sha512` (NetBox) or `sha256` (GitHub). |
| `workflows.webhooks[].prefix` | string | | Text before the hex signature in the header, e.g. `sha256=` for GitHub. |

## status

The checks of the overview page.

| Key | Type | Default | Description |
|---|---|---|---|
| `status.retry_delay` | duration | `1s` | If a check fails with an HTTP 4xx response (for example 408 when a Kea control agent runs into a timeout), dcdash waits this long and checks once more; only the second result is shown. `0` checks again at once; at most `10s`. Errors without such a response, like a server that can't be reached, are shown at once. |

## metrics

The optional Prometheus endpoint `/metrics`. The other keys are validated only when
`metrics.enabled` is true. See [monitoring.md](monitoring.md#prometheus-metrics).

| Key | Type | Default | Description |
|---|---|---|---|
| `metrics.enabled` | bool | `false` | Enables `/metrics`. |
| `metrics.listen` | string | empty | Separate plain HTTP listener for `/metrics`, `host:port`, for example `127.0.0.1:9100`. Empty: `/metrics` is served on the main listener. |
| `metrics.token` | secret | empty | Bearer token Prometheus must send. Required when `listen` is empty, optional otherwise. At least 16 characters. |

## security

Protection of data at rest. See [security.md](security.md#data-at-rest).

| Key | Type | Default | Description |
|---|---|---|---|
| `security.encryption_key` | secret | none | Key (base64, 32 bytes) that encrypts secrets in the database, such as TOTP seeds. Create one with `dcdash gen-key`. Required. See [security.md](security.md#the-encryption-key). |
| `security.previous_encryption_keys` | list of secrets | empty | Old keys, still accepted for decryption after a key rotation. Each must be a valid key. See [security.md](security.md#key-rotation). |

## log

| Key | Type | Default | Description |
|---|---|---|---|
| `log.level` | string | `info` | `trace`, `debug`, `info`, `warn` or `error`. |
| `log.format` | string | `json` | `json`, or `console` for human-readable output. |

## data_dir

| Key | Type | Default | Description |
|---|---|---|---|
| `data_dir` | string | `/var/lib/dcdash` | Directory for persistent state: the database and the ACME account and certificates. Required (must not be empty). |

## Minimal example

A working configuration with certificate files, LDAP login against Active Directory, one role
and no modules. Members of the group `dashroot` get the `root` role by default.

```yaml
server:
  listen: ":8443"
  tls:
    mode: files
    cert_file: /etc/dcdash/tls/cert.pem
    key_file: /etc/dcdash/tls/key.pem

auth:
  ldap:
    url: ldaps://dc1.example.com:636
    mode: ad
    bind_dn: dcdash-svc@example.com
    bind_password: "file:/etc/dcdash/ldap-bind.password"
    base_dn: DC=example,DC=com

roles:
  - name: auditor
    groups: ["dcdash-audit"]
    permissions:
      - "system:core:audit:read"

security:
  encryption_key: "file:/etc/dcdash/encryption.key"
```

Create the key with `dcdash gen-key > /etc/dcdash/encryption.key`, then check the file with
`dcdash config validate`.

For a commented example of every section, see [configs/config.d](../configs/config.d).
