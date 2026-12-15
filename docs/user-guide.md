# User guide

dcdash brings the Proxmox VE clusters, DNS zones and DHCP servers of a data center into one
web interface. What you see and what you can change depends on your roles; the administrators
assign them through groups in the directory. Everything you change is recorded in the audit
log with your name.

## Logging in

The bar at the top of the login page shows the version of dcdash and the display settings
(theme and language). Log in with your directory user name and password. Depending on your roles, dcdash then asks
for a code from an authenticator app (TOTP), such as Aegis, FreeOTP, Google Authenticator or
Microsoft Authenticator.

**The first time**, dcdash shows a QR code. Scan it with the app (or type in the key shown
under "Show the key for manual entry") and enter the 6-digit code the app shows. dcdash then
shows 10 **recovery codes**, only this once. Print them or keep them in a password manager:
each one works once, instead of a code from the app, if you don't have your phone.

After several wrong passwords or codes, dcdash refuses further attempts for a while (default
15 minutes). This protects your directory account from being locked by the domain.

A session ends after 8 hours, or after 30 minutes without activity (your administrator may
have set other times). An open console doesn't count as activity.

**Lost your phone?** Log in with a recovery code, then set up the app again on the account
page. If you have no recovery codes left, ask an administrator to reset your authenticator
app; you set it up again at your next login.

**Changing your domain password:** if a domain offers it, the login page has a second tile,
"Change your domain password", with a button for each domain. The button opens a page where
you change the password of your account in that domain, without logging in to dcdash (you can
still choose another domain there). Enter your account name, your current password and
the new one twice. The page shows the domain's password rules; this also works when your
password has expired or must be changed. Use the new password everywhere afterwards.

## Overview

The overview shows the state of dcdash and of every connected system, one tile each: first
dcdash itself (database, user directory, certificate, projects), then each Proxmox cluster,
DNS provider, DHCP server, NetBox, switch, firewall and Active Directory domain. The tiles of
the systems have the system's color (Proxmox purple, DNS blue, Kea green, NetBox teal,
switches cyan, OPNsense red, Active Directory violet), and the bottom line names the system
(for DNS: bind9, Cloudflare or AD DNS) and the response time of the check. The tables on the
pages of a system have its color too, every other row in a lighter shade. The UI button opens
the system's web interface in a new tab, SSH an ssh:// link, RDP a Remote Desktop file.
A tile with a red border names the problem. If a system answers a check with a client error
(HTTP 4xx, for example a timeout of the Kea control agent), dcdash checks it once more after a
second before showing the error. The page refreshes every 30 seconds.

If the configuration names a system's own interfaces, its tile shows buttons left of the
status: **UI** opens the web interface in a new tab, **SSH** the SSH client registered in
your operating system, and **RDP** downloads a Remote Desktop file that your RDP client
opens (see [configuration.md](configuration.md#general-rules)).

Many buttons show an icon instead of a text: refresh (two arrows in a circle), search
(magnifying glass), add (plus), edit (pencil), delete (trash can), and on virtual machines
start (green power symbol), shut down (red power symbol), reboot (arrow), suspend (moon), stop
(lightning) and console (screen). Hover over a button to see what it does; screen readers
read the same text.

The **top bar** lists the modules you may use: Projects, Directories, NetBox, Proxmox, DNS,
DHCP, Firewalls and Switches. "dcdash" on the left leads to the overview. On the right are the
Audit log, Sessions and Backup keys (for administrators), the documentation and your user menu.

**Messages** appear at the bottom right. Success messages disappear after a few seconds;
error messages stay, also when you change pages, until you close them with the × button.

The **Documentation** link in the top bar opens this documentation inside dcdash, in the
version that matches the running release. It is available in English only.

## Your account and settings

Open the menu with your name in the top right corner:

- **Language:** English or German. **Theme:** light, dark, or the setting of your system.
  dcdash stores both for your user, so they apply in every browser.
- **My account** shows your roles and groups, when your session ends, and the state of your
  authenticator app. There you can:
  - set up the app voluntarily, if your roles don't require it. From then on, it's required
    at every login.
  - get new recovery codes. You need a current code from the app; the old recovery codes stop
    working.
- **Log out** ends the session on the server.

## Proxmox VE

The Proxmox page shows the nodes of a cluster with their load, and the virtual machines (VMs)
and containers with state, resources and tags. Search by name, ID or tag. With more than one
cluster, choose it at the top.

- **Power actions:** start, shut down (asks the guest operating system), stop (immediately,
  like pulling the plug), reboot, suspend and resume. dcdash asks for confirmation and
  follows the Proxmox task until it's done.
- **Details:** click a guest's name. The tabs show the overview (state, usage, disks and
  network devices), the options of a VM, the configuration, the backups and the snapshots;
  recent tasks are listed below.
- **Console:** VMs open a graphical console (VNC) in the browser. The toolbar sends
  Ctrl+Alt+Del and switches to full screen. Containers open a terminal. "Text to send" types
  a text into the console when you click "Send", for example a long password or a command.
  Backslash escapes stand for special keys: `\n` Enter, `\t` Tab, `\b` Backspace, `\e`
  Escape, `\\` a backslash, `\xHH` or `\uHHHH` a character by its code (`\x03` is Ctrl+C).
  For VMs, choose the keyboard layout of the guest (English (US) or German), so dcdash
  presses the right keys; the browser remembers it.
- **Node shell:** a root shell on a node, with the "Shell" button on the node's tile. It
  requires administrator rights on the node. The tile also has UI and SSH buttons for the
  node (`node_links` in the configuration, or the endpoint named after the node).
- **Create:** if your administrator allows it for the cluster, the "Create" button (a plus)
  starts the workflow "Create a guest" with a form for a virtual machine from a template, a
  virtual machine from an ISO image, a virtual machine without image that boots from the
  network, or a container. You choose the name, the resources, one or two network
  devices and, for templates and containers, the login (password or SSH keys) and IP
  settings. Leave the ID empty to get the next free one. The form can also add a DHCP
  reservation and DNS records. After "Start", the page of the workflow instance shows the
  progress of each step; it continues if you close the page. If the reservation, a record or
  the start fails, the workflow deletes what it has created.
- **Delete:** on the guest's page, for stopped guests. You type the name to confirm. The
  guest and its disks are deleted; this can't be undone. If your administrator set up a
  workflow for deleting guests, the button starts it instead, for example to delete the DNS
  records and DHCP reservations of the guest as well.
- **Hardware:** on the page of a VM, change its options (for example memory, cores, boot
  order, guest agent), add, grow, detach, attach and delete disks, and add, change and remove
  network devices, if you may change the VM. Changes Proxmox can't apply to a running VM are
  marked as pending and take effect when the VM is started again. See
  [proxmox.md](proxmox.md#changing-virtual-machines).
- **Snapshots:** the camera button (in the list and on the guest's page) saves the state of
  the disks, for a running VM optionally with the memory. The "Snapshots" tab rolls back to a
  snapshot (changes since then are lost) or deletes one.
- **Backups:** the archive button backs the guest up to a backup storage. The "Backups" tab
  lists the backups; restore one over the stopped guest (type its name to confirm) or as a new
  guest, or delete one. For backups on a Proxmox Backup Server, click the time to browse the
  files: a click on a file downloads it, ticked files and directories download as tar.gz,
  tar.xz, tar or zip. See [proxmox.md](proxmox.md#snapshots-and-backups).

## DNS

The DNS page lists every provider (Cloudflare, bind9, Active Directory) with its zones. The
"Provider" field shows only one of them, the search finds zones of all shown providers. Click
a zone for its records. Zones and records have the DNS color of the overview tiles (blue), for
every type of provider. Next to the name of a provider are its UI, SSH and RDP buttons (if
configured) and, if it can create zones, a "Create zone" button.

- **Records:** add, change and delete A, AAAA, CNAME, MX, TXT, SRV, PTR, NS and CAA records.
  Other types, such as SOA, are shown read-only. Names are relative to the zone ("www" for
  www.example.org, "@" for the zone itself). Content uses the zone file format, for example
  `10 mail.example.org.` for MX; a name in the content ends with a dot. For Cloudflare you
  can also set "proxied" and a comment.
- **Concurrent changes:** if someone else changed the zone or the record since you loaded it,
  dcdash refuses your change and reloads the records. Check them and try again.
- **Zones:** with the permission to administer zones, you can create and delete zones. To
  delete one, you type its name to confirm. For Cloudflare, dcdash shows the name servers the
  domain must be delegated to.

## DHCP

The DHCP page lists every Kea server with its subnets, their pools and how many addresses
are in use. Next to the name of a server are its UI, SSH and RDP buttons (if configured). The
"Server" field at the top right shows only one of them; refresh is next to it. The version and
the HA state of a server are on its overview tile.

- **Leases:** the button next to a subnet lists its leases above the servers. To find a lease
  in any subnet, search at the top right by IP address, MAC address, client ID (DHCPv4),
  DUID (DHCPv6) or host name; the search covers all shown servers. × closes the leases.
  Deleting a lease frees the address; a client that still uses it gets a new lease when it
  renews. On an HA pair, dcdash deletes the lease on both servers.
- **Reservations:** the "Reservations" button of a server shows them below its subnets. Add,
  change and delete fixed addresses for a client, identified by MAC
  address, client ID or DUID. Reservations from Kea's configuration file are marked
  read-only and can only be changed there.

## NetBox

If NetBox is connected, dcdash keeps it up to date: creating, changing and deleting guests,
DHCP reservations and DNS `A`/`AAAA` records are written to NetBox. If that fails, the change
in dcdash is still made, and an error message tells you that NetBox could not be updated.

The NetBox page compares every mapped Proxmox cluster with NetBox, one section each; the
"Proxmox cluster" field at the top right shows only one. Below the guests of a cluster are
its physical machines (Proxmox nodes), and at the end the switches, each compared with its
NetBox device; "Update NetBox" sets what dcdash can (cluster, primary IP, serial number). By default it lists only guests that
differ, are missing in NetBox or exist only there; "Only differences" switches to all guests.
Templates are marked "Template" and shown with all guests only.
"Update NetBox" writes a guest's current state to NetBox, "Delete from NetBox" removes a
virtual machine that exists only in NetBox (only those dcdash created). Refresh and "Compare
DNS and DHCP" are at the top right; the latter checks the DHCP reservations and DNS records
against the addresses in NetBox and shows the result above the clusters. See
[netbox.md](netbox.md).

## Projects

A project groups what belongs together: guests, addresses, DHCP reservations, DNS names,
VLANs, prefixes, IP ranges and switch ports. Projects are defined by the administrators.

- **Assigning:** choose projects in the form of "Create a guest", with "Change
  projects" on the page of a guest, or in the dialogs of DHCP reservations and DNS records.
  You can only assign projects you have permission for.
  Switch ports get projects on the Switches page.
- **Projects page:** "Projects" in the menu lists your projects. The page of a project shows
  its guests and its objects in NetBox. "Add NetBox objects" searches NetBox for VLANs,
  prefixes, addresses, ranges and switch ports and adds them; "Remove" takes them out of the
  project again.

See [projects.md](projects.md).

## Switches

The Switches page shows an **overview** of all switches, laid out like their front panels: ▲
for ports that are up, ▼ for the others, with the VLAN below. The "Switch" selection above
it only filters the overview; "Refresh" is at the top right. The UI and SSH buttons lead to
the switch itself. An exclamation mark next to them says that the running configuration
of the switch is not saved ("write memory" is due).

**Find a device** is on the same line as the selection and the heading: enter (part of) a MAC address.
"Connected here" marks the port the device is plugged into; "Behind another switch" marks
uplinks.

The **dependency tree** button (next to the search) opens a page with all switches as a
tree. Each switch hangs below the switch it is connected to (LLDP); "Root" chooses the
switch at the top. Below each switch are its ports with the devices on them: MAC address, IP
addresses and, if available, the name from NetBox. Ports to other switches show no devices,
because those devices are below the other switch. The filter finds devices by MAC address,
IP address, name, port or VLAN. The tree is a graph: a click on a port shows or hides its
devices, dragging moves the graph and the buttons zoom. One button shows or hides all
devices, and "Switches only" shows just the switches and the links between them. The graph
can be shown in full screen and downloaded as a PNG image. "List" shows the same as tables.
See [switches.md](switches.md#dependency-tree).

The switch name opens the **details page** of that switch, with its model, firmware and
uptime and two tabs:

- **Ports:** state, speed, VLANs, LLDP neighbor and projects of each port; the filter
  searches names, descriptions, VLANs and neighbors. "Change" opens a dialog to enable or
  disable the port and change its description and VLANs (access or trunk). Uplinks to other
  switches need an extra confirmation.
- **VLANs:** the VLANs with the ports that use them. Create a VLAN on one or several switches,
  rename it, or delete it if no port uses it.

Changes take effect immediately and are saved to the startup configuration, which takes a
few seconds. See [switches.md](switches.md).

**Backups:** the archive icon on the overview backs up the configuration of all switches you
may back up; the download icon on the details page backs up one switch and downloads the
file. If the backups are encrypted, the download is the encrypted `.asc` file. See [backups.md](backups.md).

## Firewalls

The Firewalls page shows every firewall with its version, uptime, memory and the UI and SSH
buttons; the "Firewall" field at the top right shows only one, refresh is next to it. The name
of a firewall opens its details page with four tabs:

- **Health:** the gateways and services; "Restart" restarts a service.
- **VPN:** WireGuard peers with their last handshake and traffic ("Enable", "Disable"), and
  IPsec tunnels ("Restart").
- **Aliases:** create, change and delete aliases; the content has one entry per line.
- **Rules:** the filter rules, optionally of one interface. "Apply" in the rule dialog makes
  the change with a savepoint: if dcdash can't reach the firewall afterwards, OPNsense
  restores the previous rules within a minute, and the page tells you.

The archive icon on the overview backs up the configuration of all firewalls you may back
up; the download icon on the details page backs up one firewall and downloads the file. See
[firewalls.md](firewalls.md) and [backups.md](backups.md).

## Directories

The Directories page shows every Active Directory domain with the containers dcdash manages
and its UI, SSH and RDP buttons (if configured); the "Directory" field at the top right shows
only one. The domain name opens its **Users** and **Groups**; search by name, mail address or
description. Refresh at the top right reloads the open tab.

- **Users:** create a user with an initial password (usually "must change the password at
  the next logon"), change names and mail address, disable and enable, unlock after failed
  logins, reset the password, delete. The state column shows disabled, locked out and
  protected accounts; "read-only" users are outside the containers dcdash manages.
- **Groups:** create, change (also rename and change the scope), delete; the members button
  lists the direct members, where you add and remove users, groups or computers by account
  name.

What you can do depends on your permissions. Built-in and privileged accounts and groups
need a special permission. See [directories.md](directories.md).

## Workflows

A workflow is a process of several steps that dcdash runs for you, for example "register a
server": a DHCP reservation, then a DNS record. The Workflows page lists the workflows you
may start; **Start** opens a form for its input. The instance page then shows how far it is
(also as a diagram, in which done steps are green, the current ones blue and failed ones
red; **List** shows the same as a table), what each step did and the variables; it updates
itself until the workflow ends. If you may read a workflow's definition, **Definition**
shows its diagram and its file.

A workflow you start runs with your permissions: a step you aren't allowed to do stops it.
Some workflows also start by themselves: on a schedule, when another system calls a webhook,
or when something happens in dcdash; the Workflows page shows these triggers with their last
run. Such instances run with a role of their own, and administrators of the workflow see
them. A step that
failed shows an **incident** with the error; **Retry** runs it again (for example after the
cause was fixed), **Cancel instance** ends the workflow. Canceling doesn't undo what the
completed steps did. Below the workflows, you see your instances (administrators of a
workflow see everyone's). See [workflows.md](workflows.md).

Workflows can also put buttons on other pages, for example **Onboard device** in the row of
a switch port. Such a button opens the start form of its workflow with the objects of the
page filled in (the switch and the port); you see it only if you may start the workflow.

Some steps wait for you to fill in a form (a user task), for example the port of a switch or
an approval. The instance page links to it with **Fill in the form**. If you closed the
browser, **My open tasks** at the top of the Workflows page lists every form that waits for
you; it only appears while there is one. The options of a selection are the objects you may
see, and a selection that depends on another field (the ports of the chosen switch) loads
its options again when you change that field.

If you design workflows (permission `workflow:*:definition:read`), the Workflows page links
to the **Workflow editor** and the **Form editor**. Both show the file on the left and the
result on the right: the diagram of the workflow, or the form as users will see it. dcdash
checks the file while you type and marks problems at their lines. In the workflow editor,
the buttons above the file insert elements and triggers through a dialog, and choosing an
element in the diagram opens its dialog again. Nothing is saved on the server: download or
copy the file and give it to the administrator for the workflow or forms directory. See
[workflows.md](workflows.md#workflow-editor).

## Administration

Users with the corresponding permissions see more pages:

- **Audit log:** every login and every change, newest first. Filter by user, action (exactly,
  or a prefix ending with `*`, for example `dns.*`), target, result and time. "Details" shows
  what was changed.
- **Sessions:** the active sessions with user, state, client address and last activity.
  Terminate a single session or all sessions of a user. **Reset authenticator app** is for
  users who lost their phone and their recovery codes; it also ends all their sessions.
- **API tokens** (only `root`): tokens for scripts and CI pipelines that start workflows
  (`POST /api/v1/workflows/<name>/start`). Create one with a name, the role its workflows
  run as, the workflows it may start and its lifetime; copy the token right away, it is
  shown only once. **Revoke** stops it and its running instances. See
  [workflows.md](workflows.md#api-tokens).
- **Backup keys:** the OpenPGP public keys the switch and firewall backups can be encrypted
  to. A warning lists the keys the configuration (`encrypt_to`) names that are missing,
  revoked or expired: those backups fail until the key is there. Add keys by uploading a key
  file or by searching the keyserver (fingerprint, key ID or email address); compare the
  fingerprint before you add a key. Keys that a repository encrypts to can't be deleted. See
  [backups.md](backups.md#encryption).

## When something is refused

- **"You don't have permission to do this":** your roles don't include this action. Buttons
  for actions you can't use are usually hidden; ask an administrator if you need more rights.
- **"The data was changed in the meantime":** see [Concurrent changes](#dns).
- **A backend is unavailable:** the overview shows which one. Most pages say so as well;
  the other modules keep working.
