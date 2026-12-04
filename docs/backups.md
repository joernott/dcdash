# Backups

dcdash backs up the configurations of the [switches](switches.md) and
[firewalls](firewalls.md): on request in the web interface, and once a day if a schedule is
configured. It keeps them in two git repositories on the dcdash host, one commit per backup,
and pushes them to an upstream repository if one is configured.

| Device | File | Content |
|---|---|---|
| Aruba CX switch | `<switch>.cfg` | The running configuration as CLI text, as `show running-config` prints it |
| OPNsense firewall | `<firewall>.xml` | The configuration file `config.xml`, as System > Configuration > Backups downloads it |

**The backups contain secrets:** password hashes, SNMP communities, RADIUS and TACACS+ keys,
API keys, VPN keys and certificates with their private keys. dcdash doesn't encrypt them.
Treat the repositories, and anyone who may download backups, accordingly.

## Repositories

The repositories are `<data_dir>/backups/switches` and `<data_dir>/backups/firewalls`
(default `/var/lib/dcdash/backups/...`), created with mode `0700`; the files have mode
`0600`. dcdash uses a built-in git implementation, no `git` binary.

Each backup is a commit by `dcdash`. The subject names the device and who started the backup,
for example `Backup of switch sw-core (alice)`, `Backup of 3 firewalls (scheduled)`. A backup
that doesn't change the configuration makes no commit. The history shows what changed when:

```sh
cd /var/lib/dcdash/backups/switches
git log --stat
git diff HEAD~1 -- sw-core.cfg
```

Run git as the dcdash user (`sudo -u dcdash git ...`), or git refuses the repository as owned
by someone else. Don't commit to the repositories yourself: dcdash would fail to push.

## Upstream repository

Without a remote, the repositories stay on the dcdash host and are lost with it. With a
remote, dcdash pushes after every backup, over SSH only:

1. Create one empty repository per kind on your git server (GitLab, Gitea, Forgejo, GitHub,
   a plain SSH server), with access for as few people as possible.
2. Create a key pair for dcdash and register the public key as a **deploy key with write
   access** in both repositories:

   ```sh
   ssh-keygen -t ed25519 -N "" -C dcdash-backup -f /etc/dcdash/backup-deploy-key
   chown dcdash: /etc/dcdash/backup-deploy-key && chmod 600 /etc/dcdash/backup-deploy-key
   ```

3. Pin the host key of the git server. Check the fingerprint against the one your git server
   publishes before you trust it:

   ```sh
   ssh-keyscan -p 22 git.example.com > /etc/dcdash/backup-known-hosts
   ssh-keygen -lf /etc/dcdash/backup-known-hosts
   ```

4. Configure the remotes in [`backups`](configuration.md#backups):

   ```yaml
   backups:
     schedule: "02:00"
     switches:
       remote: git@git.example.com:network/switch-backups.git
       ssh_key: "file:/etc/dcdash/backup-deploy-key"
       known_hosts: /etc/dcdash/backup-known-hosts
     firewalls:
       remote: ssh://git@git.example.com:2222/network/firewall-backups.git
       ssh_key: "file:/etc/dcdash/backup-deploy-key"
       known_hosts: /etc/dcdash/backup-known-hosts
   ```

   The short form `user@host:path` always uses port 22; for another port, use
   `ssh://user@host:port/path`. dcdash pushes to the branch `main` unless `branch` says
   otherwise.

At startup, dcdash clones the remote into an empty repository directory. If the remote is
empty, or can't be reached, it starts a new repository. A push that fails doesn't lose the
backup: it is committed locally, the web interface shows the error, the audit log records it,
and the next backup pushes all missing commits.

dcdash refuses a git server whose host key isn't in `known_hosts`, and HTTPS remotes; there is
no option to skip the check.

## Creating backups

- **One device:** the download icon on the details page of a switch or firewall creates a
  backup and downloads it.
- **All devices:** the archive icon on the overview of the Switches or Firewalls page backs up
  every device you may back up, in one commit. A device that can't be read is reported; the
  others are still backed up.
- **Scheduled:** with `backups.schedule` (`"HH:MM"`, local time of the dcdash host), dcdash
  backs up all switches and all firewalls once a day.

The API has the same functions: `POST /api/v1/switches/backup`,
`POST /api/v1/switches/{switch}/backup` and `GET /api/v1/switches/{switch}/backup` (the last
stored backup; `404 no_backup` if there is none), and the same for `firewalls`. See
`api/openapi.yaml` in the repository.

## Prerequisites on the devices

- **Aruba CX:** the dcdash account reads the running configuration over the REST API
  (`GET /configs/running-config`), with the REST API enabled as in
  [switches.md](switches.md#prerequisites-on-the-switch).
- **OPNsense:** the API user needs the privilege **Diagnostics: Configuration History**
  (`api/core/backup/*`) in addition to those in [firewalls.md](firewalls.md#prerequisites-on-the-firewall).
  The privilege also allows restoring and deleting configuration history entries; dcdash only
  downloads.

## Permissions

| Permission | Allows |
|---|---|
| `switch:<switch>:backup:write` | Creating a backup of the switch and downloading it |
| `firewall:<firewall>:backup:write` | Creating a backup of the firewall and downloading it |

Downloading needs `write` as well, because a backup contains secrets that `read` doesn't
show. Note that `switch:*:*:write` and `firewall:*:*:write` include backups. The schedule
needs no permission.

## Audit

| Action | Recorded |
|---|---|
| `switch.backup`, `firewall.backup` | `target` is the device; `details` contain the file, the commit, whether it `changed` and was `pushed`, the push error and the error. Scheduled backups have the actor `dcdash`, the source `system` and `details.scheduled` |
| `switch.backup.download`, `firewall.backup.download` | A user downloaded the stored backup; `target` is the device, `details` contain the file |

## Restoring

dcdash doesn't restore configurations. Restore them with the device's own tools:

- **Aruba CX:** apply the commands of the `.cfg` file on the CLI, or copy it to the switch
  with `copy tftp://... running-config` or `copy sftp://... running-config`, then
  `write memory`.
- **OPNsense:** System > Configuration > Backups > Restore, with the `.xml` file.

## Troubleshooting

| Problem | Cause |
|---|---|
| "knownhosts: key is unknown" | `known_hosts` has no key for this host and port. For a port other than 22 the entry is written `[host]:port`. |
| "knownhosts: key mismatch" | The git server presents another key than the pinned one. Check why before you replace it. |
| "non-fast-forward" or "reference has changed concurrently" | The remote has commits the local repository doesn't have, for example because the remote couldn't be reached at startup. Stop dcdash, move `<data_dir>/backups/<kind>` aside and start dcdash again: it clones the remote and the next backup is pushed. |
| OPNsense refuses a firewall backup as forbidden | The API user lacks the privilege "Diagnostics: Configuration History". |
