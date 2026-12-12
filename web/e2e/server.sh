#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Starts dcdash for the end-to-end tests (started by playwright.config.ts).
# Uses the built binary (make build) with a fresh database, a self-signed
# certificate and the OpenLDAP test container (make test-e2e starts it).
# All keys and passwords here are test-only.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
BIN="${DCDASH_E2E_BIN:-bin/dcdash}"
DIR="${DCDASH_E2E_DIR:-.e2e}"
LDAP_URL="${DCDASH_E2E_LDAP_URL:-ldap://127.0.0.1:1389}"
LISTEN="${DCDASH_E2E_LISTEN:-127.0.0.1:18443}"

rm -rf "$DIR"
mkdir -p "$DIR"
chmod 700 "$DIR"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 \
  -subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" \
  -keyout "$DIR/key.pem" -out "$DIR/cert.pem" 2>/dev/null
"$BIN" gen-key > "$DIR/encryption.key"
# A project (task 12.8); its tag is created in the NetBox fake at startup.
mkdir -p "$DIR/projects"
cat > "$DIR/projects/webshop.yaml" <<'PROJECT'
title: Webshop
color: 2196f3
description: The new web shop
PROJECT

# A workflow (task 24.11): adds an A record in the Cloudflare fake.
mkdir -p "$DIR/workflows"
cat > "$DIR/workflows/e2e-dns.yaml" <<'WORKFLOW'
title: {en: Add a DNS record, de: DNS-Eintrag anlegen}
description: {en: Adds an A record to example.net}
input:
  type: object
  required: [name, address]
  properties:
    name: {type: string, title: Host name}
    address: {type: string, title: IPv4 address}
    note: {type: string, title: Note, writeOnly: true}
elements:
  - {id: start, type: startEvent, next: create}
  - id: create
    type: serviceTask
    name: {en: Create the record}
    action: dns.record.create
    input: {provider: cf, zone: example.net, name: "${input.name}", type: A, content: "${input.address}"}
    output: {record: "${result.id}"}
    next: end
  - {id: end, type: endEvent}
WORKFLOW

# A workflow started by the webhook e2e (task 27.4) as the role e2e-automation; it does nothing.
cat > "$DIR/workflows/e2e-hook.yaml" <<'WORKFLOW'
title: {en: Webhook receiver, de: Webhook-Empfänger}
run_as: e2e-automation
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
triggers:
  - webhook: e2e
    when: 'payload.event == "created"'
    input: {name: "${payload.name}"}
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
WORKFLOW

# A workflow with forms (task 25.9): a start form with every kind of element and a user task
# whose ports depend on the chosen switch (data sources).
cat > "$DIR/workflows/e2e-forms.yaml" <<'WORKFLOW'
title: {en: Register a host, de: Host registrieren}
description: {en: A start form and a user task with data sources}
elements:
  - {id: start, type: startEvent, form: e2e-forms-start, next: port}
  - {id: port, type: userTask, name: {en: Choose the port, de: Port wählen}, form: e2e-forms-port, next: create}
  - id: create
    type: serviceTask
    name: {en: Create the record}
    action: dns.record.create
    input: {provider: cf, zone: "${input.zone}", name: "${input.name}", type: A, content: 192.0.2.78}
    output: {record: "${result.id}"}
    next: end
  - {id: end, type: endEvent}
WORKFLOW
mkdir -p "$DIR/forms"
# The shipped workflows and forms (task 26.2), as the packages install them.
cp configs/workflows/*.yaml "$DIR/workflows/"
cp configs/forms/*.yaml "$DIR/forms/"
cat > "$DIR/forms/e2e-forms-start.yaml" <<'FORM'
title: {en: Register a host, de: Host registrieren}
elements:
  intro:
    type: static
    tag: h2
    content: {en: The host, de: Der Host}
  name:
    type: text
    label: {en: Host name, de: Hostname}
    rules: [required, hostname]
  provider:
    type: hidden
    default: cf
  zone:
    type: select
    label: {en: Zone, de: Zone}
    items: {source: dns.zones, params: {provider: provider}}
    rules: [required]
  purpose:
    type: radiogroup
    label: {en: Purpose, de: Zweck}
    items: {server: Server, camera: {en: Camera, de: Kamera}}
    default: server
  note:
    type: textarea
    label: {en: Note, de: Notiz}
    info: {en: Only for the history, de: Nur für den Verlauf}
  roles:
    type: multiselect
    label: {en: Roles, de: Rollen}
    items: {web: Web, db: DB, cache: Cache}
  labels:
    type: tags
    label: Labels
    items: {lab: Lab, prod: Prod}
  services:
    type: checkboxgroup
    label: {en: Services, de: Dienste}
    items: {ssh: SSH, http: HTTP}
  monitored:
    type: toggle
    label: {en: Monitoring, de: Überwachung}
    text: {en: Monitor the host, de: Host überwachen}
  until:
    type: date
    label: {en: Until, de: Bis}
    description: {en: Leave empty for no end, de: Leer lassen für kein Ende}
  confirm:
    type: checkbox
    label: {en: Confirmation, de: Bestätigung}
    text: {en: The host may be registered, de: Der Host darf registriert werden}
    rules: [accepted]
FORM
cat > "$DIR/forms/e2e-forms-port.yaml" <<'FORM'
title: {en: Choose the port, de: Port wählen}
elements:
  switch:
    type: select
    label: Switch
    items: {source: switches}
    rules: [required]
  port:
    type: select
    label: Port
    items: {source: switch.ports, params: {switch: switch}}
    conditions: [[switch, not_empty]]
    rules: [required]
  pin:
    type: text
    input-type: password
    label: PIN
    secret: true
    rules: [required, "digits:4"]
FORM

# Fake Proxmox API (internal/proxmox/pvefake) with the same certificate, pinned
# by its fingerprint. Playwright stops the whole process group at the end.
PVE_LISTEN="${DCDASH_E2E_PVE_LISTEN:-127.0.0.1:18006}"
go build -o "$DIR/pvefake" ./test/pvefake
"$DIR/pvefake" -listen "$PVE_LISTEN" -cert "$DIR/cert.pem" -key "$DIR/key.pem" 2>"$DIR/pvefake.log" &
PVE_FP=$(openssl x509 -in "$DIR/cert.pem" -noout -fingerprint -sha256 | cut -d= -f2)

# Fake Cloudflare API (internal/dns/cloudflare/cffake), plain HTTP on loopback.
CF_LISTEN="${DCDASH_E2E_CF_LISTEN:-127.0.0.1:18007}"
go build -o "$DIR/cffake" ./test/cffake
"$DIR/cffake" -listen "$CF_LISTEN" 2>"$DIR/cffake.log" &

# Fake Kea DHCPv4 and DHCPv6 servers (internal/dhcp/kea/keafake), plain HTTP on loopback.
KEA4_LISTEN="${DCDASH_E2E_KEA4_LISTEN:-127.0.0.1:18010}"
KEA6_LISTEN="${DCDASH_E2E_KEA6_LISTEN:-127.0.0.1:18011}"
go build -o "$DIR/keafake" ./test/keafake
"$DIR/keafake" -listen4 "$KEA4_LISTEN" -listen6 "$KEA6_LISTEN" 2>"$DIR/keafake.log" &

# Fake NetBox (internal/netbox/nbfake), plain HTTP on loopback.
NB_LISTEN="${DCDASH_E2E_NB_LISTEN:-127.0.0.1:18020}"
go build -o "$DIR/nbfake" ./test/nbfake
"$DIR/nbfake" -listen "$NB_LISTEN" 2>"$DIR/nbfake.log" &

# Fake Aruba CX switch (internal/switches/aoscx/cxfake) with the same certificate, pinned by
# its fingerprint.
CX_LISTEN="${DCDASH_E2E_CX_LISTEN:-127.0.0.1:18030}"
go build -o "$DIR/cxfake" ./test/cxfake
"$DIR/cxfake" -listen "$CX_LISTEN" -cert "$DIR/cert.pem" -key "$DIR/key.pem" 2>"$DIR/cxfake.log" &

# Fake OPNsense firewall (internal/firewalls/opnsense/opnfake) with the same certificate.
OPN_LISTEN="${DCDASH_E2E_OPN_LISTEN:-127.0.0.1:18040}"
go build -o "$DIR/opnfake" ./test/opnfake
"$DIR/opnfake" -listen "$OPN_LISTEN" -cert "$DIR/cert.pem" -key "$DIR/key.pem" 2>"$DIR/opnfake.log" &

# With DCDASH_E2E_FULL=1 (scripts/e2e-full.sh), dcdash also uses the real services of
# the docker compose environment: the bind9 primary (records, rndc, SFTP, catalog zone),
# Kea DHCPv4/DHCPv6 with the PostgreSQL host database, and the Kea HA pair.
FULL_ROLES="" FULL_DNS="" FULL_DHCP="" FULL_DIRS=""
if [[ "${DCDASH_E2E_FULL:-}" == 1 ]]; then
  FULL_ROLES='
  - name: full-e2e
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["dns:bind:static.dcdash.test:write", "dns:bind:*.e2e.dcdash.test:admin", "dhcp:kea4-db:*:write", "dhcp:kea-ha*:*:operate", "directory:it:user/e2e-*:write", "directory:it:group/e2e-*:write", "directory:it:*:read", "dns:it-dns:lab.dcdash.test:write"]'
  FULL_DNS="
    - name: bind
      type: bind
      timeout: 10s
      bind:
        nameserver: $DCDASH_IT_BIND_PRIMARY
        tsig_key: dcdash.
        tsig_secret: \"$DCDASH_IT_BIND_TSIG_SECRET\"
        tsig_algorithm: hmac-sha256
        zones: [static.dcdash.test]
        catalog_zone: catalog.dcdash.test
        rndc: {binary: \"$DCDASH_IT_RNDC\", server: $DCDASH_IT_BIND_PRIMARY, port: 953, key: \"file:$DCDASH_IT_BIND_RNDC_KEY\"}
        sftp:
          address: \"$DCDASH_IT_BIND_PRIMARY:22\"
          user: dcdash
          private_key: \"file:$DCDASH_IT_BIND_SFTP_KEY\"
          host_key: \"$DCDASH_IT_BIND_SFTP_HOSTKEY\"
          zone_dir: /zones
        new_zones:
          file_dir: /srv/sftp/zones
          options: 'update-policy { grant dcdash. zonesub ANY; }; allow-transfer { key dcdash.; 10.77.0.55; }; also-notify { 10.77.0.55; };'
          ttl: 1h
          soa: {mname: ns1.dcdash.test, rname: hostmaster.dcdash.test}
          nameservers: [ns1.dcdash.test]
    - name: it-dns
      type: ad
      ad: {directory: it, server: dc1.ad.dcdash.test, resolver: \"${DCDASH_IT_SAMBA_URL#ldaps://}\"}"
  FULL_DIRS="
  - name: it
    type: samba
    domain: $DCDASH_IT_SAMBA_DOMAIN
    servers: [{url: \"$DCDASH_IT_SAMBA_URL\", fingerprint: \"$DCDASH_IT_SAMBA_FINGERPRINT\"}]
    bind_dn: \"$DCDASH_IT_SAMBA_BIND_DN\"
    bind_password: \"$DCDASH_IT_SAMBA_BIND_PASSWORD\"
    managed_ous: [\"$DCDASH_IT_SAMBA_OU\"]"
  # The Samba DC (directory it, test/integration/samba): its DNS, and a group of a project.
  printf 'title: AD E2E\ngroups:\n  it: [lab-admins]\n' > "$DIR/projects/ad-e2e.yaml"
  FULL_DHCP="
    - {name: kea4-db, family: v4, url: \"$DCDASH_IT_KEA4_URL\", insecure: true, username: dcdash, password: \"$DCDASH_IT_KEA_PASSWORD\"}
    - {name: kea-ha1, family: v4, url: \"$DCDASH_IT_KEA_HA1_URL\", insecure: true, username: dcdash, password: \"$DCDASH_IT_KEA_PASSWORD\", ha_group: ha}
    - {name: kea-ha2, family: v4, url: \"$DCDASH_IT_KEA_HA2_URL\", insecure: true, username: dcdash, password: \"$DCDASH_IT_KEA_PASSWORD\", ha_group: ha}"
fi

mkdir -p "$DIR/config.d"
cat > "$DIR/config.d/00_dcdash.yaml" <<EOF
server:
  listen: "$LISTEN"
  tls: {mode: files, cert_file: $DIR/cert.pem, key_file: $DIR/key.pem}
auth:
  ldap:
    url: "$LDAP_URL"
    insecure: true
    mode: generic
    bind_dn: "cn=dcdash-svc,ou=services,dc=dcdash,dc=test"
    bind_password: "svc-test-only"
    base_dn: "ou=people,dc=dcdash,dc=test"
    group_base_dn: "ou=groups,dc=dcdash,dc=test"
roles:
  # bob: no TOTP required, power actions and consoles (no node shell), creating and
  # deleting guests with IDs 5000-5999, snapshots and backups of db (102);
  # alice is in dashroot (root, TOTP required).
  - name: vm-operator
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["proxmox:*:*:console"]
  - name: vm-backups
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["proxmox:lab:qemu/102:admin"]
  - name: vm-creator
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["proxmox:lab:qemu/5*:admin", "proxmox:lab:lxc/5*:admin"]
  - name: dns-editor
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["dns:cf:*:write"]
  - name: dhcp-operator
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["dhcp:kea4:192.0.2.0/24:write", "dhcp:kea4:*:read", "dhcp:kea6:*:read"]
  - name: netbox-user
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["netbox:netbox:*:write", "project:*:objects:write", "proxmox:lab:lxc/200:write"]
  - name: switch-operator
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["switch:sw1:*:read", "switch:sw1:port/1/1/5:write", "switch:sw1:vlan/4*:write", "switch:sw1:backup:write"]
  - name: firewall-operator
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["firewall:fw1:*:read", "firewall:fw1:wireguard/*:operate", "firewall:fw1:alias/e2e_*:write", "firewall:fw1:rule/lan:write", "firewall:fw1:backup:write"]
  - name: backup-keys
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["system:core:backupkeys:write"]
  - name: e2e-automation
    groups: []
    permissions: ["workflow:e2e-hook:instance:operate"]
  - name: workflow-user
    groups: [dcdash-vm]
    require_totp: false
    permissions: ["workflow:e2e-dns:instance:operate", "workflow:e2e-forms:instance:operate", "workflow:create-guest:instance:operate", "workflow:*:definition:read"]
$FULL_ROLES
proxmox:
  clusters:
    - name: lab
      endpoints: [{url: "https://$PVE_LISTEN", fingerprint: "$PVE_FP"}]
      ui: "https://pve.example.com:8006"
      ssh: "root@pve.example.com"
      token_id: "dcdash@pve!e2e"
      token_secret: "e2e-test-only"
      console: {username: "console@pve", password: "console-e2e"}
      provisioning:
        vmids: ["5000-5999"]
        storages: [local-lvm, ceph]
        image_storages: [local]
        bridges: [vmbr0]
        vlans: ["100-199"]
        limits: {cores: 8, memory: 16G, disk: 200G}
dns:
  providers:
    - name: cf
      type: cloudflare
      cloudflare:
        api_token: "cf-e2e-test-only"
        base_url: "http://$CF_LISTEN/client/v4/"
$FULL_DNS
dhcp:
  servers:
    - {name: kea4, family: v4, url: "http://$KEA4_LISTEN", insecure: true, username: dcdash, password: "kea-e2e-test-only"}
    - {name: kea6, family: v6, url: "http://$KEA6_LISTEN", insecure: true, username: dcdash, password: "kea-e2e-test-only"}
$FULL_DHCP
directories:
$FULL_DIRS
netbox:
  url: "http://$NB_LISTEN"
  insecure: true
  token: "nbt_e2e.netbox-e2e-test-only"
  clusters: {lab: "Lab"}
firewalls:
  - name: fw1
    url: "https://$OPN_LISTEN"
    ui: "https://fw1.example.com"
    ssh: "fw1.example.com"
    rdp: "jump.example.com"
    tls: {fingerprint: "$PVE_FP"}
    api_key: e2e-key
    api_secret: "opn-e2e-test-only"
switches:
  - name: sw1
    url: "https://$CX_LISTEN"
    tls: {fingerprint: "$PVE_FP"}
    username: dcdash
    password: "cx-e2e-test-only"
    netbox_device: sw-e2e
# The switch backups are encrypted to the key of fixtures/backup-key.asc (task 22.2), which
# zz-backup-keys.spec.ts adds to the keyring; no keyserver search.
backups:
  keyserver: none
  switches:
    encrypt_to: ["6FAC EDAB 7A78 1E62 8450  B235 A346 51BA FBBE BB44"]
projects:
  dir: "$DIR/projects"
workflows:
  dir: "$DIR/workflows"
  forms_dir: "$DIR/forms"
  webhooks:
    - {name: e2e, secret: "e2e-webhook-secret-test-only"}
security:
  encryption_key: "file:$DIR/encryption.key"
log: {level: warn, format: console}
data_dir: $DIR/data
EOF
# A second file: the configuration directory is merged.
echo 'metrics: {enabled: true, token: "metrics-e2e-test-only"}' > "$DIR/config.d/06_metrics.yaml"
chmod 600 "$DIR"/config.d/*.yaml
exec "$BIN" --config "$DIR/config.d" serve
