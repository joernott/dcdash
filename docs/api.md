, `bootFileName` and `bootFileOption` (option 67) |# REST API and API tokens

Everything the web interface does goes through dcdash's REST API under `/api/v1`, and the
API is described in [`api/openapi.yaml`](../api/openapi.yaml). Scripts, CI pipelines and other
services such as the [Foreman smart proxy](#foreman-smart-proxy) use the same API with an
**API token** instead of a login.

## API tokens

A token is bound to a role and has the permissions of that role as it is configured now. Only
`root` creates and revokes tokens: on the page **API tokens** of the administration, or on
the server with `dcdash token`:

```sh
sudo -u dcdash dcdash token create foreman --role foreman-proxy --api --days 366
sudo -u dcdash dcdash token list
sudo -u dcdash dcdash token revoke foreman
```

- `--api` (the checkbox *Allow the whole REST API*) lets the token use every endpoint under
  `/api/v1`, except those bound to a person (see below).
- `--workflow NAME` (repeatable, the ticked workflows) lets the token start these workflows
  with `POST /api/v1/workflows/{name}/start` (see [workflows.md](workflows.md#api-tokens)).
  A token needs `--api`, at least one workflow, or both.
- The secret is shown once; dcdash stores only its SHA-256 hash. A token expires after 90
  days by default (`--days`, at most 366). Revoke tokens that are no longer used; the token
  list shows the last use.

Give a token its own role, without groups, with only the permissions its script or service
needs (see [permissions.md](permissions.md)), for example:

```yaml
roles:
  - name: dns-automation
    groups: []                       # nobody logs in with this role
    permissions:
      - "dns:cloudflare-prod:example.com:write"
```

## Requests

Send the token in the `Authorization` header. Requests with a token need neither a session
cookie nor a CSRF token:

```sh
TOKEN=$(cat /etc/foreman-proxy/dcdash.token)
curl -H "Authorization: Bearer $TOKEN" https://dcdash.example.com/api/v1/dns/providers
curl -H "Authorization: Bearer $TOKEN" \
  "https://dcdash.example.com/api/v1/dns/providers/cloudflare-prod/zones/example.com/records?name=www&type=A"
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "www", "type": "A", "content": "192.0.2.10", "ttl": 300}' \
  https://dcdash.example.com/api/v1/dns/providers/cloudflare-prod/zones/example.com/records
```

- **Permissions** are checked as for a user with the token's role: a missing permission is
  `403 forbidden`, and lists contain only what the role may read.
- **Changes** are audited with the actor `token:<name>` and the source `token`, like a
  user's changes. Reading isn't audited.
- **Refused tokens** get `401 invalid_token` (unknown, revoked or expired) or `403
  forbidden` (the token may only start workflows, or its role isn't configured any more).
  Each refusal is audited as `api_token.use`.
- **Endpoints bound to a person** need a session and answer `403 session_required`: the
  login, TOTP, the user's own preferences, sessions, consoles and node shells, and the
  administration (which needs `root`, a role a token can't have).
- **Workflows** that the role may start (`workflow:<name>:instance:operate`) can be started
  with `POST /api/v1/workflows/{name}/instances` as well. The instance runs as the token's
  role, and workflows with user tasks can't be started.

### Useful filters

| Request | Returns |
|---|---|
| `GET /api/v1/dns/providers` and `GET .../providers/{provider}/zones` | The providers and zones the role may read |
| `GET .../zones/{zone}/records?name=www&type=A` | Only the matching records (`name` relative to the zone or fully qualified, `type`, `content`) |
| `GET /api/v1/dhcp/servers/{server}/subnets` | The readable subnets with their pools and option data (routers, name servers, ...) |
| `GET /api/v1/dhcp/servers/{server}/leases?subnet=ID` or `?by=hw-address&q=MAC` | The leases of a subnet, or a search |
| `GET /api/v1/dhcp/servers/{server}/reservations?subnet=ID` | The reservations of a subnet, with `nextServer` and `bootFileName` |

## Foreman smart proxy

The plugins in [joernott/dcdash-foreman_proxy](https://github.com/joernott/dcdash-foreman_proxy)
let Foreman's smart proxy create DNS records and DHCP reservations through dcdash. Foreman's
smart proxy has only one DNS and one DHCP provider, and none for Cloudflare. With the plugins,
dcdash forwards each record to the provider of its zone (for example forward zones in
Cloudflare and reverse zones in bind9) and each reservation to the Kea server of its subnet.
The plugin repository describes the installation and the settings. In dcdash, create a role
and a token for the smart proxy:

```yaml
roles:
  - name: foreman-proxy
    groups: []
    permissions:
      - "dns:*:example.com:write"            # forward zones of the hosts
      - "dns:*:*.in-addr.arpa:write"         # reverse zones
      - "dhcp:dhcp4-a:10.15.*:write"         # subnets of the hosts (write includes read)
```

`dhcp4-a` stands for the name of the DHCP server in dcdash, the one in the plugin's
`:servers`. If the role can't read the server, dcdash leaves it out of the server list, and
the plugin logs `no DHCPv4 server …` and Foreman reports the subnet as not found.

```sh
sudo -u dcdash dcdash token create foreman-proxy --role foreman-proxy --api --days 366
```

Put the secret into a file readable only by `foreman-proxy` (for example
`/etc/foreman-proxy/dcdash.token`), set `:token_file` in `dns_dcdash.yml` and
`dhcp_dcdash.yml` to it, and renew the token before it expires: Foreman's DNS and DHCP
orchestration fails with `401 invalid_token` once it has expired.

Before a record can be created, the plugin reads the existing records of the name. For bind9
zones this is a zone transfer: `allow-transfer` of each zone must contain dcdash's TSIG key
(see [dns.md](dns.md)), or the record fails with "the DNS backend refused the request".

On a smart proxy with an address in each of the hosts' networks, the plugin setting
`:next_server: local` gives each reservation the smart proxy's address in the host's subnet
as next server, instead of Foreman's single TFTP server name.

For UEFI HTTP boot, use smart_proxy_dcdash 0.1.2 or later: it stores the boot URL as option 67
(`bootFileOption`) with the smart proxy's address instead of its name, because neither UEFI
firmware nor GRUB's UEFI HTTP driver resolve names, and the Debian installer would load a URL
in the `file` field as its preseed file. See [dhcp.md](dhcp.md#boot-fields-and-subnet-options).
