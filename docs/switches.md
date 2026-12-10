# Switches: Aruba CX

dcdash manages Aruba CX switches (AOS-CX 10.x, for example the 6000, 6100 and 6200 series):

- **Overview:** inventory and health of each switch on the overview page.
- **Ports:** state, speed, VLANs, LLDP neighbors and PoE of all ports.
- **Port changes:** enable and disable, description, access VLAN, trunk VLANs.
- **VLANs:** create (on several switches at once), rename and delete.
- **Find a device:** search a MAC address on all switches; the port where the device is
  connected comes first.
- **NetBox:** port and VLAN changes are written to NetBox, and ports show their projects.

Every change is saved to the startup configuration ("write memory") right away and recorded
in the audit log. The design and the behavior it's based on are described in
[ADR 0008](adr/0008-aruba-cx.md). dcdash was tested with an Aruba 6000 and firmware 10.08.

```yaml
switches:
  - name: sw-core                      # used in the UI and in permissions (switch:sw-core:...)
    url: https://10.0.0.2
    tls:
      fingerprint: "11:37:4E:...:DA:F4"  # SHA-256 of the switch certificate
    username: dcdash
    password: "file:/etc/dcdash/switch-dcdash.password"
    netbox_device: sw-core             # optional: the switch's device in NetBox
```

## Prerequisites on the switch

1. Enable the REST API in the VRF that dcdash reaches the switch through, and allow changes:

   ```text
   https-server vrf mgmt                # or: https-server vrf default
   https-server rest access-mode read-write
   ```

   With `access-mode read-only`, dcdash can only show the switch.
2. Create a local account for dcdash (or one in TACACS+/RADIUS). The role `administrators`
   allows changes, `operators` only reading:

   ```text
   user dcdash group administrators password plaintext <password>
   ```

3. A switch allows only a few REST sessions per user. dcdash keeps one session per switch
   and reuses it, so don't use the dcdash account in other tools.

## Certificate

The factory certificate of an Aruba CX switch is self-signed, and its subject (for example
`CN=switch,SN=<serial number>`) is no host name, so it can't be checked against a CA. Pin it
with `tls.fingerprint` instead:

```sh
openssl s_client -connect 10.0.0.2:443 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256
```

The fingerprint changes when the switch creates a new certificate (for example after
`crypto pki` changes or a reset); dcdash then reports the switch as unreachable and logs the
new fingerprint. If you install a certificate of your CA on the switch, use `tls.ca_file`
instead.

## Sessions

dcdash logs in when it first needs the switch and keeps the session. The switch ends idle
sessions after 20 minutes and all sessions after 8 hours; dcdash then logs in again and
repeats the request. dcdash logs out when it stops.

## Overview

The Switches page shows all switches at a glance over the full width, laid out like their
front panels: per switch two rows (two more per stack member). The SFP (uplink) ports come
first, in two columns (25 and 26, 27 and 28 on a 24-port switch; 49 to 52 on a 48-port
switch), then a small gap and up to 24 columns of the other ports: 1 and 2 in the first
column, 3 and 4 in the second and so on. Each
port shows ▲ (up) or ▼ (no link or disabled) and its VLAN; the native VLAN of a trunk is
underlined and italic. The first column has the switch name (to its details page with the ports and VLANs) and the UI
and SSH buttons. Columns a smaller switch doesn't have stay empty.

Each switch has a box of its own, with a small gap to the next one; the columns line up
across the switches.

An exclamation mark next to the UI and SSH buttons (also on the switch tile of the dcdash
overview and on the details page) says that the running configuration differs from the
startup configuration: someone changed the switch without "write memory". dcdash compares
both configurations in CLI format (`GET /configs/running-config` and `startup-config`, as
"show running-config" prints them). The JSON form (`/fullconfigs`) can't be used: firmware
10.08 adds a default QoS DSCP map entry to the startup configuration, so the two differ even
right after a save. The switch takes several seconds (about 10 on an Aruba 6000) to render
both, so the pages load without waiting and the mark appears when the comparison is done. The
result is cached for a minute; "Refresh" compares again. Changes made in dcdash are saved
right away and clear the mark. If the comparison fails, for example because the account may
not read the startup configuration, no mark is shown and dcdash logs a warning.

## Ports

The "Switches" page shows one switch at a time; choose it at the top. The "Ports" tab lists
the physical ports and LAGs:

| Column | Meaning |
|---|---|
| Port | The name, "uplink" for a port to another switch, the LAG a port belongs to |
| State | "Up", "No link" or "Disabled" (shut down), the speed and the PoE power |
| VLANs | "Access" with the VLAN, or "Trunk" with the native VLAN and the allowed VLANs ("all" if not restricted) |
| LLDP neighbor | Name, port and management address of the device at the other end |
| Projects | The projects of the port's NetBox interface (with `netbox_device`) |

A port is an **uplink** if it is a trunk or its LLDP neighbor is a switch (the capability
"Bridge"). The filter searches port names, descriptions, VLANs and neighbors.

## Changing a port

"Change" opens the port dialog. Users with `operate` may only enable and disable the port;
with `write` they may also change the description (up to 64 ASCII characters) and the VLANs:

- **Access:** the port carries one VLAN untagged.
- **Trunk:** the native VLAN is untagged, the allowed VLANs are tagged (for example
  `10, 20-25`). "Allow all VLANs" removes the restriction.

The VLANs of a port in a LAG are set on the LAG. Changing an **uplink** needs an extra
confirmation, because a wrong VLAN or a disabled uplink can cut off the switch or the
network behind it.

A change takes effect immediately. dcdash then saves the configuration, which takes a few
seconds (about 10 seconds on a 6000). If saving fails, the change stays active, and a
message says that it isn't saved; it is lost when the switch restarts. Changes on the same
switch are made one after the other, so that two users don't overwrite each other.

## VLANs

The "VLANs" tab lists the VLANs with the ports that use them. "Create VLAN" creates a VLAN
(ID 2 to 4094, name up to 32 characters) on the chosen switches; the dialog shows the result
for each switch. "Rename" changes the name. "Delete" is offered only for VLANs that no port
uses: dcdash refuses to delete a VLAN in use (it would cut off its ports) and VLAN 1.

## Finding a device

"Find a device" searches the MAC address tables of all switches. Enter at least 4 hex digits;
colons, dashes and dots are ignored, so part of an address is enough. Each hit shows the
switch, port, VLAN and the port description:

- **Connected here:** the MAC address was learned on an access port: the device is connected
  to this port.
- **Behind another switch:** the port is an uplink; the device is somewhere behind it.

Hits on access ports come first. Switches that could not be searched are named above the
results.

## Dependency tree

The tree button on the overview opens the dependency tree of the switches
(`GET /api/v1/switches/topology`). Two switches are linked when one is the LLDP neighbor of
the other. dcdash recognizes a known switch by its LLDP chassis ID (the `system_mac` of the
switch), its system name (the host name or the name in dcdash, without domain) or its
management address (the host of its `url`). The root is the switch with the most links to
other switches; "Root" chooses another one, and the browser remembers it. Every other switch
hangs below the first switch that reaches it. Redundant links appear as "Also connected".
Switches without a link to the others form trees of their own.

The tree shows as a **graph** at first; "List" shows it as tables instead, which is easier
to read with a screen reader, and the browser remembers the choice. The graph is laid out
with [d3-hierarchy](https://d3js.org/d3-hierarchy/cluster) and drawn as SVG, from left to
right: each switch, then its ports, then the switches and devices on each port. Every leaf
has a row of its own. A device shows its MAC address, its IP addresses and its name;
hovering over a node shows the details (VLANs, LLDP name, the link to the parent switch).
Ports with more than five devices start collapsed (a filled circle); a click, Enter or Space
opens and closes them. One button switches between "Show all devices" and "Hide all
devices" for all ports. "Switches only" leaves out the devices and the ports without a link
to another switch, which shows the structure of a large network at a glance; "Switches and
devices" brings them back. With a filter, all ports are open and show only what matches, and
both buttons are off. "Full screen" shows the graph and its buttons on the whole screen
(Escape ends it). "Download as PNG image" saves the graph as it is shown, with the open
ports, the display mode and the filter, at twice the size for sharp text
(`switch-tree-<date>.png`; very large graphs are scaled down to fit a browser canvas). Further links between
switches (redundant links) are dashed lines from the port to the other switch. The graph
moves by dragging its background and zooms with the buttons or Ctrl + mouse wheel; "Fit to
the window" shows all of it. A switch name opens its details page.

The leaves are the devices on the ports of each switch:

- The MAC addresses the switch learned on the port, one leaf per address with its VLANs.
- The LLDP neighbors of the port. A neighbor whose chassis ID is one of those MAC addresses
  adds its system name to that leaf. A neighbor without a MAC address as chassis ID is a
  leaf of its own.

Ports to other known switches have no leaves: those devices are leaves of the other switch.
A port to a switch that dcdash doesn't know names that switch (LLDP) and lists all MAC
addresses behind it. The IP addresses come from the ARP and neighbor tables of all switches
(`/system/vrfs/*/neighbors`; on access switches they usually only know their own subnet),
the LLDP management address and NetBox. With `netbox:<name>:ipam:read`, dcdash looks up
each MAC address in NetBox (MAC address objects, NetBox 4.2 and later). It shows the device
or virtual machine the address is assigned to, with the interface, and adds the addresses
of that interface. If NetBox fails, the tree is shown without names, with a warning.

The tree reads the ports, the MAC address table and the ARP table of every switch the user
may see, so it takes a few seconds; "Refresh" reads them again. Devices on ports the user
may not read are left out.

## NetBox

With `netbox_device` set and NetBox configured (see [netbox.md](netbox.md)), dcdash
writes changes to NetBox:

| Change | NetBox |
|---|---|
| A port is changed | The interface of the device with the port's name: description, enabled, 802.1Q mode (`access`, `tagged`, `tagged-all`), untagged and tagged VLANs. VLANs that NetBox doesn't know are left out and noted |
| A VLAN is created | The VLAN with this ID (in `netbox.vlan_group` or `netbox.site`, if set) is created with the tag if NetBox doesn't have it |
| A VLAN is renamed or deleted | The NetBox VLAN is renamed or deleted only if dcdash created it (it has the tag). NetBox VLANs are shared by all switches, so others keep their name and stay; the outcome notes it |

dcdash never creates or deletes interfaces of a device: they come from the device type in
NetBox. A failed write-back doesn't undo the change on the switch; it is shown and audited
as `netbox.sync`.

The "Projects" column shows the projects of each port's NetBox interface; "Change projects"
adds the port to projects or removes it (see [projects.md](projects.md)).

## Backups

The archive icon on the overview backs up the running configuration of all switches, the
download icon on the details page backs up one switch and downloads the file. dcdash keeps
the backups in a git repository and can push them upstream and back up daily; see
[backups.md](backups.md).

## Health

The overview page shows each switch with model, host name and firmware, or why it isn't
available:

| Message | Cause |
|---|---|
| The switch rejected dcdash's credentials | Wrong user name or password, or the account is locked |
| Too many sessions are open on the switch | The account has the maximum number of REST sessions open, for example in other tools. They end after 20 minutes of inactivity |
| The switch is not reachable | Network, firewall, REST API not enabled in the VRF, or the certificate doesn't match the fingerprint (see the log) |

## Permissions

Permissions have the form `switch:<switch>:<resource>:<action>`. Resources are
`port/<interface>` (for example `port/1/1/5`) and `vlan/<id>`:

| Permission | Allows |
|---|---|
| `switch:<switch>:*:read` | Seeing the switch, all ports and VLANs, searching MAC addresses, and the switch in the dependency tree |
| `switch:<switch>:port/<port>:read` | Seeing a port (and MAC addresses learned on it, also in the dependency tree) |
| `switch:<switch>:port/<port>:operate` | Enabling and disabling the port |
| `switch:<switch>:port/<port>:write` | Changing the description and VLANs of the port |
| `switch:<switch>:vlan/<id>:write` | Creating, renaming and deleting the VLAN |
| `switch:<switch>:backup:write` | Creating a backup of the configuration and downloading it |

Examples: `switch:*:port/1/1/*:operate` (enable and disable the ports of the first member of
all switches), `switch:sw-core:vlan/4*:write` (VLANs 4, 40-49 and 400-4094 on sw-core). A
user sees a switch with `read` on any of its resources. Give `write` on uplink ports only
to network administrators. See [security.md](security.md#switch-permissions).

## Audit

| Action | Recorded |
|---|---|
| `switch.port.update` | `target` is `<switch>/<port>`; `details` contain the state before and after, the change, whether the configuration was saved, and the outcome of the NetBox write-back |
| `switch.vlan.create`, `switch.vlan.update`, `switch.vlan.delete` | `target` is `<switch>/vlan/<id>`; `details` contain the ID, the name (and the previous name), whether the configuration was saved, and the NetBox outcome |
| `switch.backup`, `switch.backup.download` | A backup was created or downloaded, see [backups.md](backups.md#audit) |
