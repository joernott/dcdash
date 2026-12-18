 or `grub2/grubx64.efi` |
| `bootFileOption` | string | Optional; DHCPv4 option 67, always sent, e.g. an `http://` URL for UEFI HTTP boot |# Workflows

A workflow is a process that dcdash runs step by step: it calls the same actions as the web
interface (create a DNS record, configure a switch port, create a VM, ...), decides between
paths, waits, retries, and undoes completed steps when something fails. Workflows are files
in a subset of BPMN, written in YAML or JSON. The design is described in
[ADR 0011](adr/0011-workflow-engine.md).

- [Running workflows](#running-workflows)
- [Workflow files](#workflow-files)
- [Triggers](#triggers)
- [Elements](#elements)
- [Expressions](#expressions)
- [Errors, retries and incidents](#errors-retries-and-incidents)
- [Compensation](#compensation)
- [Actions](#actions)
- [Creating guests](#creating-guests)
- [Examples](#examples)
- [Limits](#limits)
- [Example](#example)

## Running workflows

The **Workflows** page lists the workflows the user may start or see. **Start** opens a form
with the start variables of the workflow (see [Start variables](#start-variables)). After the
start, the instance page shows:

- the state: *Running*, *Incident* (a step failed and waits), *Completed* or *Canceled*;
- the diagram of the workflow with the state of every element (see below);
- the current steps, with the message of a running action, when a waiting step continues,
  and the error of a step with an incident;
- the start variables and the instance variables;
- the completed tasks that a compensation could undo;
- the history of every step.

The page reloads every few seconds until the instance ends. **Retry** continues the steps with
an incident: a task runs its action again. **Cancel instance** ends it: running actions are
stopped, and what the completed tasks did stays (cancel doesn't undo anything).

An instance runs **as the user who started it**. Before every action dcdash checks that
user's permissions as they are now, with the groups the user has in the directory now: a
workflow can't do more than its starter may, and a user who loses a permission can't
finish a running workflow with it. Every action writes its usual audit entry, with the
instance ID in the details (`workflowInstance`). Instances that start without a user (a
schedule, a webhook, an event or an API token, see [Triggers](#triggers)) run as a role
instead.

**Diagram.** dcdash draws a workflow as a read-only diagram: the elements from left to right
by their order in the flow, service tasks as boxes with their action, gateways as diamonds
(× exclusive, + parallel), events as circles (a thick one ends, a double one is a timer or a
compensation throw event, ↺), boundary events on the lower edge of their task, compensation
tasks dashed below the task they undo. Flows back to an earlier element (loops) run below
the elements; the condition of a gateway's flow is its tooltip. On the instance page, the
elements show what the instance did: green done, blue active (thick), red an incident, yellow
undone by compensation. **List** shows the same as a table with every element, its type,
action and the elements it continues with (with the conditions); screen readers use the
list. Users with `workflow:<name>:definition:read` open **Definition** on the Workflows page:
the diagram and the file of the workflow. The diagram can't be edited: the files are the
source (ADR 0011).

Who may do what (see [permissions.md](permissions.md#workflows)):

| Permission | Allows |
|---|---|
| `workflow:<name>:definition:read` | Seeing the workflow and its file; `workflow:*:definition:read` also opens the workflow and form editors |
| `workflow:<name>:instance:operate` | Starting it; seeing, retrying and canceling one's own instances |
| `workflow:<name>:instance:admin` | Seeing, retrying and canceling the instances of all users |

dcdash keeps ended instances for `workflows.retention` (default 90 days). Instances that
haven't ended continue after a restart of dcdash; see [Restarts](#restarts).

## Workflow files

Each workflow is a file `<name>.yaml` or `<name>.json` in the workflow directory
(`workflows.dir`, default `/etc/dcdash/workflows`, see
[configuration.md](configuration.md#workflows)). The name is the file name: lower-case
letters, digits and `-`, at most 64 characters. dcdash reads the directory at startup and
every `workflows.reload_interval` (default one minute). An invalid file is skipped; the
overview page shows the error.

Check files before deploying them:

```sh
dcdash workflow validate                       # the files in workflows.dir
dcdash workflow validate new-vm.yaml lib/      # single files or directories
```

The command checks the structure, the paths between the elements, the expressions, the input
schema and the actions, without a running dcdash. `docs/workflow.schema.json` is a JSON
Schema of the file format for editors (it can't check everything the validator does).

**Versions.** An instance runs with the version of the file it started with, to its end, even
if the file changes or is removed. dcdash stores each version by the SHA-256 of the file;
the instance page shows it.

A file has these fields:

```yaml
title: {en: Add a DNS record, de: DNS-Eintrag anlegen}   # required
description: {en: Adds an A record}                       # optional
input:                                                    # optional: the start variables
  type: object
  required: [name]
  properties:
    name: {type: string, title: Host name}
ui:                                                       # optional: buttons on pages
  - {slot: dns.zone.toolbar, label: {en: Add a record, de: Eintrag anlegen}, icon: add}
run_as: dns-automation                                    # optional: the role of triggers
elements:                                                 # required: the process
  - {id: start, type: startEvent, next: create}
  - ...
```

**Texts** (`title`, `description` and the `name` of an element) are a string or a text per
language, `{en: ..., de: ...}`; `en` is required, a missing `de` falls back to it.

### Workflow editor

Designers with `workflow:*:definition:read` find **Workflow editor** on the workflows page
(and **Open in the workflow editor** on the definition of a workflow). It is a design tool:
the files in `workflows.dir` remain the only source, and nothing is stored on the server.

- **Left:** the file, with line numbers, search (Ctrl+F) and undo. While you type, dcdash
  checks it against the published schema ([workflow.schema.json](workflow.schema.json)) and
  as it checks the files it loads: the parser, forms, data sources, actions, `run_as`,
  webhooks and called workflows. Problems are marked at their lines and listed on the right;
  a click on one selects its line. The **Name** is the file name; a loaded workflow of the
  same name is replaced in the check, so that changing an existing workflow doesn't report
  it as defined twice.
- **Right:** the diagram. It stays at the last version dcdash could read while the text is
  broken. Choosing an element (click, or Tab and Enter) selects its YAML and opens its
  dialog; the element at the cursor is marked.
- **Insert an element:** a button per element type and one for triggers. Each opens a dialog
  for the properties of the element: ID, names in English and German, next elements, the
  action with its input and output fields, forms, flows with conditions, durations, retries,
  polling and compensation. The lists come from the running dcdash (its actions, forms,
  roles, webhooks and workflows). **Insert** adds the element after the one at the cursor;
  in an element's dialog, **Apply** replaces its text. Short elements are written on one
  line, long ones as a block; comments inside a replaced element are lost.
- **New**, **Open a workflow** (one that dcdash loaded), **Download** and **Copy**. The draft
  stays in the browser until it is replaced.

API: `POST /api/v1/workflow-editor/check` returns the problems with their lines and the
diagram, `GET /api/v1/workflow-editor/catalog` the lists of the dialogs and
`GET /api/v1/workflow-editor/forms/{name}` the file of a loaded form.

### Buttons on pages

Besides the Workflows page, a workflow can put a button on the pages of dcdash. The pages
offer **slots**; `ui` lists the slots of the workflow:

```yaml
ui:
  - slot: switches.port.actions                # required: one of the slots below, once each
    label: {en: Onboard device, de: Gerät anbinden}   # required
    icon: add                                  # optional: an icon of dcdash
    when: 'context.switch != "core"'           # optional: show it only if this holds
```

The button is shown to users who may start the workflow (`instance:operate`) and for whom
`when` holds. It opens the start page with the **context** of the page: the objects it
shows, by the keys of the slot. Fields of the start form (or the generated form) with the
name of a key are filled in with its value; the user can change them. The instance keeps
the context as `context` (for expressions, `${context.switch}`), and dcdash refuses a start
from a slot whose button the workflow doesn't have or that isn't shown for the context.

`when` sees `context` and `starter` (`username`, `displayName`); a condition that fails at
run time hides the button. dcdash checks the slots, icons and conditions when it loads the
file (and `dcdash workflow validate`). A button with an icon shows only the icon, its label
is the tooltip; in a toolbar it is as large as the other buttons there, in the actions of
a row as small as theirs.

| Slot | Place | Context |
|---|---|---|
| `proxmox.cluster.toolbar` | Proxmox page, above the guests of a cluster | `cluster` |
| `proxmox.guest.actions` | Page of a guest, next to its actions | `cluster`, `node`, `type` (`qemu` or `lxc`), `vmid` (a number), `name` |
| `proxmox.guest.delete` | Page of a guest: the red Delete button (see below) | `cluster`, `node`, `type`, `vmid`, `name` (as above) |
| `dns.zone.toolbar` | Page of a DNS zone | `provider`, `zone` |
| `dhcp.subnet.actions` | DHCP page, in the row of a subnet | `server`, `subnet` (its ID), `prefix` |
| `netbox.toolbar` | NetBox page | `netbox` (the name of the instance) |
| `switches.switch.toolbar` | Switches page of one switch, next to its links | `switch` |
| `switches.port.actions` | Switches page, in the row of a port | `switch`, `port` |
| `firewalls.firewall.toolbar` | Firewalls page of one firewall, next to its links | `firewall` |
| `directories.directory.toolbar` | Directories page of one directory, next to its links | `directory` |
| `projects.project.toolbar` | Page of a project | `project` |

A workflow in `proxmox.guest.delete` takes over the red Delete button of a guest: the button
keeps its colour and is enabled only for a stopped guest, but opens the start page of the
workflow instead of the deletion dialog. Its label is the tooltip; the icon is always
`delete`. Users who may start the workflow see the button even without `admin` on the
guest. If several workflows have a button there, the first one (by name) counts.

Icons: `add`, `back`, `backup`, `close`, `console`, `ctrlAltDel`, `definition`, `delete`,
`download`, `edit`, `exitFullscreen`, `file`, `fit`, `folder`, `formEditor`, `fullscreen`,
`leases`, `members`, `password`, `power`, `reboot`, `refresh`, `restore`, `search`, `send`,
`snapshot`, `stop`, `suspend`, `tree`, `unlock`, `unsaved`, `workflowEditor`, `zoomIn`, `zoomOut`.

### Start variables

`input` is a [JSON Schema](https://json-schema.org/) (draft 2020-12) of type `object`. The
start form has one field per property, in the order of the file:

| Schema | Field |
|---|---|
| `type: string` | Text |
| `type: string` with `writeOnly: true` or `format: password` | Password; the value is secret (see below) |
| `type: integer`, `type: number` | Number |
| `type: boolean` | Checkbox |
| `enum` of strings | Selection |
| anything else (arrays, objects) | JSON text |

The label is the property's `title` (a string, as JSON Schema requires), otherwise its name;
`description` is shown as a hint, `default` fills the field, `required` makes it a required
field. dcdash checks the values against the whole schema when the instance starts (also
`pattern`, `minimum`, `format`, ...). For more control (layout, bilingual labels, rules,
conditions, data sources), give the start event a form (see [Forms](#forms)).

**Secret start variables** (`writeOnly: true` or `format: password`) are kept encrypted in the
database (with the key of `security.encryption_key`), shown as `[secret]` everywhere, and
deleted when the instance ends. Pass them only to action inputs; a value copied into an
instance variable is not protected. Secret action inputs (the `password` of
`proxmox.guest.create`) are not kept with the completed task either.

## Triggers

Besides the start by a user (the Workflows page and the buttons on pages), triggers start a
workflow without a user.

### Service identity

An instance started by a trigger has no user. It runs as the role named by `run_as`, a role
of the configuration (`roles`, see [security.md](security.md#roles-and-permissions)); `root`
can't be used. Its starter is `workflow:<name>` with the source `system`: the audit log shows
this actor for the start, the actions and the end. Before every action dcdash checks the
permissions of the role as configured now; a role that was removed gives the incident
`forbidden`.

```yaml
run_as: dns-automation
```

```yaml
# 30_roles.yaml
roles:
  - name: dns-automation
    groups: []                       # no user gets the role by a group
    permissions: ["dns:cf:*.example.net:write"]
```

A workflow with `run_as` can't have user tasks: they wait for the user who started the
instance, and there is none. A called workflow runs with the same identity; a user task in it
stops with the incident `not_supported`. dcdash refuses a `run_as` role that isn't
configured when it loads the files, and `dcdash workflow validate` without arguments checks
it against the configuration. A user who starts such a workflow from the Workflows page
still runs it as themselves. Instances of a trigger are seen by the users with
`workflow:<name>:instance:admin`.

### Schedules

`triggers` lists the triggers of the workflow: schedules, [webhooks](#webhooks) and
[events](#events); they need `run_as`. A schedule starts the workflow at the times of a cron expression:

```yaml
run_as: dns-automation
triggers:
  - schedule: "0 6 * * 1-5"      # minute, hour, day of month, month, day of week
    timezone: Europe/Berlin       # optional; default: the time zone of the server
    overlap: false                # optional; see below
    input: {zone: example.net}    # optional: the start variables
```

- `schedule` has the five fields of cron: numbers, `*`, lists (`1,15`), ranges (`1-5`), steps
  (`*/10`) and the names of months and days (`JAN`, `MON`), or one of `@yearly`,
  `@monthly`, `@weekly`, `@daily` and `@hourly`. A time that the change to summer time
  skips is left out. A time that the change back repeats runs once if the hour is fixed
  (`30 2 * * *`), but in both hours if the schedule runs every hour (`*/15 * * * *`).
- `input` is checked against the input schema when dcdash loads the file. The start form
  is for users and isn't used.
- Without `overlap: true`, a run is skipped (and logged) while an instance that a schedule
  started hasn't ended, for example when it waits with an incident.
- dcdash checks the schedules every 15 seconds: a run starts up to 15 seconds late. The next
  run is planned when dcdash starts and when the file changes; runs missed while dcdash
  didn't run aren't repeated.
- A start that fails (invalid input, the limit of instances) is audited as a failed
  `workflow.start` with the actor `workflow:<name>`; a successful one has the details
  `trigger` and `schedule`.

The Workflows page shows each schedule with its next and last run.

### Webhooks

Other systems start workflows with a signed request, for example a NetBox webhook when a
virtual machine is created. The webhook is configured in `workflows.webhooks` (see
[configuration.md](configuration.md#workflows)) with a secret; a workflow names it in a
trigger:

```yaml
run_as: netbox-automation
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
    cluster: {type: string}
triggers:
  - webhook: netbox
    when: 'payload.event == "created" and payload.object_type == "virtualization.virtualmachine"'
    input:
      name: "${payload.data.name}"
      cluster: "${payload.data.cluster?.name ?? ''}"
```

- The sender posts JSON to `https://<dcdash>/api/v1/webhooks/<name>` with the HMAC of the
  body in a header: by default `X-Hook-Signature` with HMAC-SHA512 in hex, as NetBox sends
  it. In NetBox, create a webhook with this URL, the method `POST`, the content type
  `application/json` and the secret, and an event rule that uses it.
- `when` and `input` see `payload`, the JSON body, and `headers`, the request headers by
  lower-case name (without `Authorization` and `Cookie`). Without `when` every request
  starts the workflow. `input` is checked against the input schema for every request.
- Every workflow with a trigger on the webhook whose condition holds starts, as its
  `run_as` role; the instances may run at the same time. The answer (`202`) lists the
  started instances and the workflows that failed: a failed condition or mapping, input
  that the schema refuses, the limit of instances.
- A request with a missing or wrong signature gets `401`; one for an unknown webhook `404`.
  The body may have at most 1 MiB.
- Every request is audited as `webhook.receive` with the actor `webhook:<name>`; the starts
  as `workflow.start` with the details `trigger: webhook` and `webhook`.
- The signature proves the sender, not that the request is new: someone who recorded a
  signed request could send it again. Use HTTPS, and design workflows that a repeated
  request doesn't harm (for example, check whether the record exists).
- A trigger on a webhook that isn't configured makes the file invalid; `dcdash workflow
  validate` without arguments checks it against the configuration.

### Events

A workflow can react to what happens in dcdash: every successful entry of the
[audit log](security.md#recorded-actions) is an event. A trigger names the action, exactly or
as a prefix with `*`:

```yaml
run_as: dns-automation
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
triggers:
  - event: dns.record.create        # or dns.record.*, dns.*
    when: 'event.target == "cf/example.net" and event.details.type == "A"'
    input: {name: "${event.details.name}"}
```

`when` and `input` see `event`:

| Field | Value |
|---|---|
| `event.action`, `event.target`, `event.result` | As in the audit log (`result` is always `success`) |
| `event.actor`, `event.actorSource` | Who did it: a user, `workflow:<name>`, `token:<name>`, ... |
| `event.details` | The details of the entry, see [security.md](security.md#recorded-actions) |
| `event.time`, `event.id` | The time (RFC 3339) and the ID of the entry |
| `event.instance`, `event.workflow` | The workflow instance that caused the entry, and its workflow; empty if none |

- Only successful entries are events. Every workflow with a matching trigger whose
  condition holds starts as its `run_as` role; the instances may run at the same time.
- Events are delivered right after the entry is written, in order, at most once: they are
  kept in memory, so events of the last moments before dcdash stops are lost. Use a
  schedule to catch up where that matters.
- An event that an instance caused (its actions, its start and end) links to it. An
  instance started by such an event comes one step later in a chain; a chain of at most
  `workflows.max_event_depth` instances (default 3) is started, so a workflow that reacts
  to its own events (`workflow.start`) can't loop forever. A start refused by the limit is
  audited as a failed `workflow.start` with the error.
- The details of an event may contain what the role of the workflow couldn't read itself
  (for example the name of a record in another zone). Only administrators write workflow
  files; check what a workflow passes on.
- The starts are audited as `workflow.start` with the details `trigger: event`, `event`
  (the action), `eventId`, `depth` and `causedBy` (the instance that caused the event).

### API tokens

Scripts and CI pipelines start workflows with an API token:

```sh
curl -X POST https://dcdash.example.com/api/v1/workflows/add-dns-record/start \
  -H "Authorization: Bearer dcd_0123456789abcdef_..." \
  -H "Content-Type: application/json" \
  -d '{"input": {"zone": "example.net", "name": "www", "address": "192.0.2.10"}}'
```

The answer is the instance (`201`), with its `id` for `GET /api/v1/workflow-instances/{id}`
in a session. Only `root` creates tokens: on the page **API tokens** of the administration,
or on the server with `dcdash token create`:

```sh
sudo -u dcdash dcdash token create ci-dns --role dns-automation \
  --workflow add-dns-record --workflow delete-dns-record --days 90
sudo -u dcdash dcdash token list
sudo -u dcdash dcdash token revoke ci-dns
```

- A token is bound to a role (any configured role but `root`) and to the workflows it may
  start. A token can also be allowed the whole REST API (`--api`, see [api.md](api.md));
  then it can start the workflows its role may start with `POST /api/v1/workflows/{name}/instances`
  as well. Its instances run as that role, like a service account: the starter is
  `token:<name>` with the source `token` and the trigger `api`. The workflow's `run_as`
  doesn't apply; it is the identity of the schedules.
- The secret is shown once; dcdash stores only its SHA-256 hash. A token expires after 90
  days by default (`--days`, at most 366).
- A workflow with user tasks can't be started with a token: nobody could fill in the form.
  A workflow it calls that reaches a user task stops with the incident `not_supported`.
- The input is checked against the input schema and, if the start event has a form, against
  the form with the data sources the token's role may read.
- A revoked or expired token can't start workflows; its running instances stop with the
  incident `forbidden` at their next action.
- Every use is audited as `api_token.use` with the actor `token:<name>`: successful starts,
  refused tokens (`denied`) and failed starts (`failure`). The instances' actions have the
  same actor.
- A token that doesn't list the workflow, or a workflow that doesn't exist, gets `404`;
  a missing, invalid, revoked or expired token gets `401`.

## Elements

`elements` is a list of elements. Every element has an `id` (a letter, then letters, digits,
`_` or `-`; at most 64 characters; unique in the file), a `type`, and optionally a `name`.
The flow between them is written on the source element: `next` names the following element.

Every element must be reachable from the start event and have a path to an end event (except
compensation tasks, which are run by compensation only). A field that a type doesn't have is
an error, so that typos are noticed.

| Type | Fields | What it does |
|---|---|---|
| `startEvent` | `next`, `form` | Where the instance starts; exactly one. |
| `endEvent` | `terminate` | Ends the token. The instance completes when no token is left; with `terminate: true` it completes at once and the other tokens are stopped. At least one. |
| `serviceTask` | `action`, `input`, `output`, `retries`, `timeout`, `poll`, `compensation`, `next` | Runs an [action](#actions). |
| `exclusiveGateway` | `flows` | Takes the first flow whose condition holds, in the order of the file, or the default flow. |
| `parallelGateway` | `next` | With several `next`: starts the paths in parallel. With several incoming flows: waits until a token arrived on each, then continues with one. |
| `intermediateTimerEvent` | `wait`, `next` | Waits for a duration (at most 30 days). |
| `boundaryEvent` | `attached_to`, `event`, `error_code`, `after`, `next` | Catches an error of a task, or interrupts it after a time. |
| `intermediateThrowEvent` | `compensate`, `task`, `next` | Undoes completed tasks ([compensation](#compensation)). |
| `callActivity` | `workflow`, `input`, `output`, `timeout`, `next` | Runs another workflow as a child instance and waits for it. |
| `userTask` | `form`, `next` | A step that waits until the user who started the instance fills in the form (see [Forms](#forms)); each field sets an instance variable. A timer boundary event can end the wait. |

Durations are written like `30s`, `5m`, `2h` or `1h30m`.

### serviceTask

```yaml
- id: create
  type: serviceTask
  name: {en: Create the record, de: Eintrag anlegen}
  action: dns.record.create
  input: {provider: cf, zone: example.net, name: "${input.name}", type: A, content: "${address}"}
  output: {record: "${result.id}"}
  retries: 3          # 0 to 10: repeat on unavailable, backend or timeout errors
  timeout: 2m         # the action fails with timeout after this time
  next: notify
```

- `action`: the ID of the action, see [Actions](#actions). An action of a module that isn't
  configured makes the step stop with the incident `unknown_action`.
- `input`: the input of the action, with [expressions](#expressions). The fields must match
  the action's input; an unknown field fails the task with `invalid`.
- `output`: instance variables to set from the result, e.g. `{record: "${result.id}"}`.
- `retries`, `timeout`: see [Errors, retries and incidents](#errors-retries-and-incidents).
- `poll`: run the action again until a condition on its result holds. Only actions that can
  be repeated safely (idempotent, see the action list) can be polled:

  ```yaml
  poll: {until: "result.linkUp", every: 10s, timeout: 10m}
  ```

  `every` is at least 1s; after `timeout` the task fails with the error code `timeout`.
- `compensation`: the ID of a service task that undoes this one (see
  [Compensation](#compensation)).

### exclusiveGateway

```yaml
- id: by-purpose
  type: exclusiveGateway
  flows:
    - {when: 'input.purpose == "camera"', to: camera-vlan}
    - {when: 'input.purpose in ["printer", "scanner"]', to: office-vlan}
    - {to: server-vlan, default: true}
```

`when` is a condition ([expression](#expressions) without `${ }`). At most one flow is the
default; it has no condition. If no flow is taken, the step stops with the incident
`no_flow`.

### parallelGateway

```yaml
- {id: fork, type: parallelGateway, next: [dns, dhcp]}
- {id: dns, type: serviceTask, action: dns.record.create, input: {...}, next: join}
- {id: dhcp, type: serviceTask, action: dhcp.reservation.create, input: {...}, next: join}
- {id: join, type: parallelGateway, next: done}
```

Only a parallel gateway may have more than one `next`. A parallel gateway with more than one
incoming flow is a join.

### boundaryEvent

A boundary event is attached to a service task, user task or call activity. It has no
incoming flow; `next` is where the token continues instead of the task's `next`.

```yaml
- {id: create-failed, type: boundaryEvent, attached_to: create, event: error, error_code: conflict, next: exists}
- {id: any-error, type: boundaryEvent, attached_to: create, event: error, next: undo}
- {id: too-slow, type: boundaryEvent, attached_to: wait-link, event: timer, after: 15m, next: notify}
```

- `event: error` catches a failure of the task: with `error_code` only that
  [error code](#errors-retries-and-incidents), without it every failure. The first matching
  boundary event in the order of the file is taken. Retries come first: an error is caught
  only when the task has no retries left.
- `event: timer` interrupts the task after `after` (a running action is canceled) and
  continues at the boundary event.

### callActivity

```yaml
- id: network
  type: callActivity
  workflow: guest-network          # the name of another workflow
  input: {mac: "${guest.networks[0].mac}", address: "${input.address}"}
  output: {record: "${result.record}"}
  timeout: 1h
  next: done
```

The called workflow runs as a child instance of the same user, with `input` as its start
variables (checked against its schema; invalid input fails the step with `invalid`). When it
completes, `result` in `output` is its instance variables. If it is canceled, the step fails
with `canceled`; after `timeout` with `timeout`. The child instance is listed with a link to
its parent; canceling the parent cancels it too.

## Forms

A start event or a user task can name a form: `form: <name>` refers to the file
`<name>.yaml` or `<name>.json` in `workflows.forms_dir` (default `/etc/dcdash/forms`). The
browser shows it with [Vueform](https://vueform.com); dcdash checks the submitted values
again with the same rules, so a form can't be bypassed. The design is in
[ADR 0012](adr/0012-workflow-forms.md).

**Form editor.** Designers with `workflow:*:definition:read` find **Form editor** on the
workflows page: the form file is on the left, the form as users will see it on the right,
with the options of its data sources (with the designer's permissions). dcdash checks the
file while it is typed; problems (unknown elements, rules or data sources) are marked at
their lines, and the form stays at the last version dcdash could read. **Check** sends the
entered values to dcdash, which checks them as it checks a submitted form and shows the
values a workflow would get. **Open a form** loads a form of `workflows.forms_dir`. Nothing
is stored on the server: the draft stays in the browser until it is replaced, and
**Download** or **Copy** take it to the forms directory. `dcdash workflow validate --forms
<dir>` checks the files before they are deployed.

```yaml
title: {en: Onboard hardware, de: Hardware anbinden}
elements:                    # field name -> element, in the order shown
  intro:
    type: static
    tag: h2
    content: {en: The device, de: Das Gerät}
  purpose:
    type: radiogroup
    label: {en: Purpose, de: Zweck}
    items: {server: Server, camera: {en: Camera, de: Kamera}}
    rules: [required]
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
  mac:
    type: text
    label: {en: MAC address, de: MAC-Adresse}
    rules: [required, mac]
  password:
    type: text
    input-type: password
    secret: true
    rules: ["min:12"]
```

**Elements** (`type`): `text` (with `input-type` text, email, password, number or url),
`textarea`, `select`, `multiselect`, `tags`, `radiogroup`, `checkboxgroup`, `checkbox` and
`toggle` (with `text` next to them), `date` (`YYYY-MM-DD`), `hidden` (always its `default`)
and `static` (`content` with `tag` p, h1 to h4; no value). A form is a flat list: each field
is one variable, named like instance variables (a lower-case letter, then letters, digits or
`_`).

**Fields of an element**: `label`, `info` (a tooltip), `description`, `placeholder`, `text`,
`default`, `rules`, `items`, `input-type`, `conditions`, `columns` (Vueform's sizes, 1 to
12), `disabled` (shows `default`, which the user can't change), `secret`, `content` and
`tag`. Texts are a string or `{en: ..., de: ...}` with English required; the user sees their
language. Unknown fields are errors.

**Options** (`items`) are a mapping of values to labels, a list of `{value, label}`, or a data
source: `{source: <name>, params: {<parameter>: <field>}}` loads the options with the
permissions of the user, and loads them again when one of the fields in `params` changes
(the ports of the chosen switch). dcdash loads the options again when the form is submitted
and refuses a value that isn't one of them. A source only returns the objects the user may
read; a parameter whose field is empty gives no options. `dcdash workflow validate` and the
start of dcdash refuse a form that names an unknown source or other parameters.

| Source | Parameters | Options (value) |
|---|---|---|
| `proxmox.clusters` | | Proxmox clusters |
| `proxmox.nodes` | `cluster` | nodes of the cluster |
| `proxmox.templates` | `cluster` | VM templates (VM ID); with provisioning only those that may be cloned |
| `proxmox.storages` | `cluster`, `node` | storages of the node; with provisioning the allowed ones for disks |
| `proxmox.bridges` | `cluster`, `node` | bridges and SDN VNets of the node; with provisioning only the allowed ones |
| `proxmox.isos` | `cluster`, `node` | ISO images on the image storages of the node (volume); only with provisioning |
| `proxmox.ostemplates` | `cluster`, `node` | container templates on the image storages of the node (volume); only with provisioning |
| `proxmox.vmids` | `cluster` | the ranges of VM IDs of new guests (`min-max`); only with provisioning |
| `netbox.vlans` | | VLANs in the configured VLAN group or site (VLAN ID) |
| `netbox.prefixes` | `vlan` | prefixes of the VLAN in the configured VRF |
| `dns.providers` | | DNS providers |
| `dns.zones` | `provider` | zones of the provider |
| `dns.reversezones` | `provider` | reverse zones of the provider (`in-addr.arpa`, `ip6.arpa`), for PTR records |
| `dns.forwardzones` | `provider` | forward zones of the provider (all but the reverse zones), for A, AAAA and CNAME records |
| `dhcp.servers` | | DHCP servers |
| `dhcp.subnets` | `server` | subnets of the server (subnet ID) |
| `directories` | | directories |
| `directory.groups` | `directory` | groups of the directory (sAMAccountName) |
| `projects` | | projects (name) |
| `switches` | | switches |
| `switch.ports` | `switch` | ports of the switch |
| `firewalls` | | firewalls |
| `firewall.aliases` | `firewall` | aliases of the firewall |

Only the sources of configured modules exist at run time; the browser loads them from
`GET /api/v1/form-sources/{source}` with the parameters in the query (at most 2000 options).

**Rules** have the names and meaning of Vueform's: `required`, `nullable`, `min`, `max`,
`between`, `size` (numbers with `numeric` or `integer` and for number inputs, the count of a
list, otherwise the length of a text), `integer`, `numeric`, `boolean`, `accepted`,
`email`, `url` (http, https or ftp; private addresses are allowed), `ip`, `ipv4`, `ipv6`,
`uuid`, `alpha`, `alpha_num`, `alpha_dash`, `digits:<n>`, `in:<a>,<b>`, `not_in:...`,
`regex:<expression>`, `not_regex:...` (without slashes; only syntax that Go and JavaScript
share), `same:<field>`, `different:<field>`, and dcdash's own `mac`, `cidr` (a network like
`192.0.2.0/24`), `hostname` and `vmid:<field>` (a VM ID; dcdash also checks it against the
ranges of new guests of the cluster in `<field>` and names them if it is outside). A field
without `required` may stay empty; its other rules only check a value that was entered. On a
list, the rules for single values check every entry.

**Conditions** show a field only if all of them hold: `[field, value]`,
`[field, operator, value]` with `=`, `!=`, `in`, `not_in` (with a list), or
`[field, empty]` and `[field, not_empty]`. A hidden field is neither checked nor
submitted; its variable is empty (`nil`).

**Values.** A start form fills the start variables (`input`); if the workflow has an
`input` schema, every field must be one of its properties and every required property a
field. The start form replaces the generated one: dcdash checks the start variables first
with the form (rules, options of data sources, unknown fields), leaves out the fields its
conditions hide and the empty ones, and then checks the rest with the schema. A user task
sets one instance variable per field, which the expressions after it use by name: `dcdash
workflow validate` refuses names that no form field or output sets. In a user task,
`default` may be a template over the instance (`"${input.name}-01"`), evaluated when the
form is opened; a start form has no instance yet, so its defaults are plain values. Fields
with `secret: true` (in a start form as in a user task) are kept encrypted like secret start
variables, shown as `[secret]` and deleted when the instance ends.

**User tasks** wait for the user who started the instance: nobody else sees the form. The
instance page links to it, and **My open tasks** on the workflows page lists the forms
that wait, so that a task can be completed after closing the browser. Completing a task is
audited as `workflow.task.complete` with the names of the fields, not their values. A timer
boundary event on the task ends the wait.

A running instance keeps the forms it started with; changed form files apply to new
instances.

## Expressions

Values in `input` and `output` are templates: `${...}` is an expression, everything else is
text. A value that is exactly one expression keeps the type of its result (number, list,
object, ...); otherwise the results are written into the text (objects and lists as JSON).
`$${` is a literal `${`. Conditions (`when`, `poll.until`) are expressions without `${ }`.

The language is [expr](https://expr-lang.org/docs/language-definition): operators
(`==`, `!=`, `<`, `and`, `or`, `not`, `in`, `matches`, `??`, `? :`), member access
(`port.name`, `result.networks[0].mac`, `vars["my-var"]`), and the built-in functions of expr
such as `lower`, `upper`, `trim`, `split`, `join`, `len`, `filter`, `map`, `first`, `int`,
`string`, `now`, `date`. Expressions can't read files, use the network or call Go methods,
and are compiled when the file is loaded: an error names the file, the element and the line.

Names an expression can use:

| Name | Value |
|---|---|
| `input` | The start variables |
| *variable name* | An instance variable, set by an `output` mapping |
| `vars` | All instance variables |
| `result` | The result of the action or the called workflow; only in `output` and `poll.until` |
| `starter` | `username`, `displayName` of the user who started the instance |
| `instance` | `id`, `workflow`, `started` (RFC 3339) |
| `context` | The context of the page when the workflow is started from a button (see [Buttons on pages](#buttons-on-pages)); empty otherwise |

Instance variable names start with a lower-case letter, followed by letters, digits or `_`
(at most 64), and can't be one of the names above or a function name. An expression may only
use variables that some `output` mapping of the file sets.

Functions of dcdash:

| Function | Result |
|---|---|
| `cidrHost(prefix, n)` | The n-th address of a prefix: `cidrHost("10.1.2.0/24", 5)` is `"10.1.2.5"`; negative n counts from the end (-1 is the last address). |
| `inPrefix(address, prefix)` | Whether the address is in the prefix: `inPrefix("10.1.2.5", "10.1.2.0/24")` is `true`. |
| `ipFamily(address)` | `4` or `6`. |
| `reverseName(address)` | The name of the PTR record: `reverseName("10.1.2.5")` is `"5.2.1.10.in-addr.arpa."`. |

## Errors, retries and incidents

When an action fails, it fails with an error code:

| Code | Meaning | Retried |
|---|---|---|
| `invalid` | The input is wrong | no |
| `forbidden` | The starter lacks a permission | no |
| `not_found` | The object doesn't exist | no |
| `conflict` | It exists already, or changed meanwhile | no |
| `unavailable` | The backend can't be reached | yes |
| `backend` | The backend failed or refused | yes |
| `timeout` | The task's `timeout` or `poll.timeout` passed | yes |
| `canceled` | A called instance was canceled | no |

A failed task is retried up to `retries` times for the codes marked *yes*, with a delay that
doubles from 10 seconds up to 5 minutes. Then an error boundary event that matches the code
takes over; without one, the step stops with an **incident**. An incident is visible on the
instance page and in the audit log (`workflow.incident`); the instance waits until a user
retries or cancels it.

The engine itself stops a step with an incident for these codes:

| Code | Cause |
|---|---|
| `expression` | An expression failed (e.g. a missing field) |
| `no_flow` | No flow of an exclusive gateway was taken |
| `unknown_action` | The action isn't available: its module isn't configured |
| `unknown_workflow` | The called workflow isn't loaded |
| `step_limit` | The instance entered more than `workflows.max_steps` elements (an endless loop?) |
| `lifetime` | The instance ran longer than `workflows.max_lifetime`; a retry allows the same time again |
| `interrupted` | dcdash restarted while an action ran that can't be repeated safely |
| `variables` | The instance variables got larger than 1 MiB |
| `compensation` | What undoes a task isn't available |

If the directory can't tell the starter's groups (it isn't reachable), the step waits and
tries again a minute later.

### Restarts

dcdash writes the state of every instance to its database before an action starts and after
it ends. After a restart it continues the instances: timers and polls go on, an idempotent
action that was running runs again, and another action that was running stops with the
incident `interrupted`, because dcdash can't know whether it happened. Check the object, then
retry (the action runs again) or cancel.

## Compensation

Compensation undoes the tasks an instance completed, for example when a later step fails. A
throw event starts it:

```yaml
- {id: failed, type: boundaryEvent, attached_to: firewall, event: error, next: undo}
- {id: undo, type: intermediateThrowEvent, compensate: true, next: rolled-back}
- {id: rolled-back, type: endEvent}
```

It undoes all completed tasks that can be undone, the last one first, one after the other;
with `task: <id>` only the completions of that task. A task can be undone if

- it names a compensation task: `compensation: <id>` of a service task that has no incoming
  or outgoing flow; its input mapping sees the variables of the instance, or
- its action has an undo action (see the list below): its input is made from the input and
  the result of the task, e.g. `dns.record.create` is undone by `dns.record.delete` with the
  ID of the created record. A run that changed nothing (a VLAN or tag that existed already)
  counts as undone without running the undo action.

Nothing is undone implicitly: canceling an instance or an incident doesn't compensate. A
failed compensation is an incident; a retry continues with the task that failed.

## Actions

Every action checks the starter's permissions like the web interface does, and writes the
same audit entries. *Idempotent* actions can be repeated with the same input without harm:
they can be polled and are run again after a restart. *Undo* is the action that undoes it.

### DNS

**`dns.record.create`** — Creates a DNS record in a zone. An A or AAAA record also sets the
DNS name of its address in NetBox. Needs `dns:<provider>:<zone>:write`. Undo:
`dns.record.delete`.

| Input | Type | |
|---|---|---|
| `provider` | string | DNS provider (`dns.providers[].name`) |
| `zone` | string | Zone name |
| `name` | string | Fully qualified name, or relative to the zone (`www`, `@`) |
| `type` | string | `A`, `AAAA`, `CNAME`, `TXT`, `MX`, ... |
| `content` | string | Record data |
| `ttl` | integer | Optional; seconds |
| `proxied` | boolean | Optional; Cloudflare's proxy flag (A, AAAA, CNAME) |
| `comment` | string | Optional; Cloudflare only |

Output: `provider`, `zone`, `id`, `name`, `type`, `ttl`, `content`, `proxied`, `comment`,
`version`, and `netbox` (`status`, `error`) for the NetBox write-back.

**`dns.record.delete`** — Deletes a record by its ID; a record that doesn't exist is no error.
Idempotent. Needs `dns:<provider>:<zone>:write`. Input: `provider`, `zone`, `id`. Output:
`deleted` (false if it didn't exist), `netbox`.

**`dns.record.find`** — Finds the records of a zone by `name` (fully qualified or relative to
the zone), `type` and `content`; empty fields match every record, at most 500 records.
Idempotent. Needs `dns:<provider>:<zone>:read`. Input: `provider`, `zone`, `name`, `type`,
`content`. Output: `provider`, `zone`, `records` (`id`, `name`, `type`, `ttl`, `content`, ...),
whose IDs are the input of `dns.record.delete`.

### DHCP

**`dhcp.reservation.create`** — Creates a host reservation in the host database of a Kea
server and writes its addresses to NetBox. Needs `dhcp:<server>:<subnet>:write`. Undo:
`dhcp.reservation.delete`.

| Input | Type | |
|---|---|---|
| `server` | string | DHCP server (`dhcp.servers[].name`) |
| `subnetId` | integer | Kea subnet ID; or `subnet` |
| `subnet` | string | Subnet prefix, e.g. `192.0.2.0/24`; or `subnetId`. Neither: a global reservation (`dhcp:<server>:global:write`) |
| `identifierType` | string | `hw-address`, `client-id` (DHCPv4) or `duid` (DHCPv6) |
| `identifier` | string | The MAC address, client ID or DUID |
| `ipAddresses` | list of strings | Optional; reserved addresses |
| `prefixes` | list of strings | Optional; delegated prefixes (DHCPv6) |
| `hostname` | string | Optional |
| `nextServer` | string | Optional; DHCPv4 boot server (an IPv4 address) |
| `bootFileName` | string | Optional; DHCPv4 boot file name, e.g. `pxelinux.0` or an `http://` URL |

Output: `server`, `subnetId`, `subnet`, `identifierType`, `identifier`, `ipAddresses`,
`prefixes`, `hostname`, `nextServer`, `bootFileName`, `bootFileOption`, `storedOn` (the server that stores it: an HA partner with the host database if the server has none), `netbox`.

**`dhcp.reservation.delete`** — Deletes a reservation; one that doesn't exist is no error.
Idempotent. Needs `dhcp:<server>:<subnet>:write`. Input: `server`, `subnetId` or `subnet`,
`identifierType`, `identifier`. Output: `deleted`, `netbox`.

### Switches

**`switch.mac.find`** — Finds the port a MAC address was seen on, on all switches the user may
read or on one. Idempotent. Needs read on the ports. Input: `mac`, optionally `switch`.
Output: `query`, `found` (seen on an access port), and that port's `switch`, `port`, `vlan` (the first one if there are several);
`results` (every sighting: `switch`, `mac`, `vlan`, `port`, `portDescription`, `uplink`,
`from`) and `errors` (`switch`, `error`) of switches that couldn't be asked.

**`switch.port.get`** — Reads a port. Idempotent. Needs `switch:<switch>:port/<port>:read`.
Input: `switch`, `port`. Output: `switch`, `name`, `type`, `description`, `enabled`,
`adminUp`, `linkUp`, `speedMbps`, `mode` (`access` or `trunk`), `vlan`, `trunkVlans`,
`allVlans`, `nativeTagged`, `lag`, `members`, `neighbors` (LLDP), `poe`, `uplink`.

**`switch.port.configure`** — Changes a port, saves the configuration and writes the port to
NetBox. Idempotent. Needs `switch:<switch>:port/<port>:write`, or `operate` if only `enabled`
changes. Undo: itself, restoring the settings it changed.

| Input | Type | |
|---|---|---|
| `switch` | string | Switch (`switches[].name`) |
| `port` | string | Interface, e.g. `1/1/5` |
| `enabled` | boolean | Optional |
| `description` | string | Optional |
| `mode` | string | Optional; `access` or `trunk` |
| `vlan` | integer | Optional; access VLAN, or native VLAN of a trunk |
| `trunkVlans` | list of integers | Optional; allowed VLANs of a trunk; an empty list allows all |

Fields that are left out stay as they are. Output: `port` (as `switch.port.get`), `before`
(the port before the change), `saved`, `saveError`, `netbox`.

**`switch.vlan.create`** — Creates a VLAN on a switch, saves the configuration and writes the
VLAN to NetBox. A VLAN with the ID and the name is no error (nothing is undone then); another
name is a conflict. Idempotent. Needs `switch:<switch>:vlan/<id>:write`. Undo:
`switch.vlan.delete`. Input: `switch`, `id` (2 to 4094), `name`. Output: `switch`, `id`,
`name`, `changed`, `saved`, `saveError`, `netbox`.

**`switch.vlan.delete`** — Deletes a VLAN that no port uses (otherwise a conflict); a missing
VLAN is no error. Idempotent. Same permission. Input: `switch`, `id`. Output as above.

### Firewalls

**`firewall.alias.add`** — Adds entries (addresses, networks, ...) to an existing alias and
applies the aliases. Idempotent. Needs `firewall:<firewall>:alias/<alias>:write`. Undo:
`firewall.alias.remove` with the entries the alias didn't have. Input: `firewall`, `alias`,
`entries` (list). Output: `firewall`, `alias`, `changed` (the entries added), `content` (all
entries).

**`firewall.alias.remove`** — Removes entries from an alias and applies the aliases; entries it
doesn't have are no error. Idempotent. Same permission. Input: `firewall`, `alias`, `entries`.
Output as above; `changed` are the entries removed.

### NetBox

**`netbox.guest.sync`** — Writes the current state of a Proxmox guest (name, resources, disks,
interfaces, addresses) to NetBox, like the comparison page. Idempotent. Needs
`proxmox:<cluster>:<type>/<vmid>:read` and write on the guest or `netbox:<netbox>:sync:write`.
Input: `cluster`, `type` (`qemu` or `lxc`), `vmid`. Output: `status`, `error`.

**`netbox.tag.create`** — Creates a tag in NetBox; an existing tag with the slug is left as it
is (and not undone). Idempotent. Needs `netbox:<netbox>:sync:write` and the write-back
(`netbox.write_back`). Undo: `netbox.tag.delete`. Input: `slug`, `name` (default: the slug),
`color` (six hex digits, default `9e9e9e`), `description`. Output: `slug`, `id`, `changed`.

**`netbox.tag.delete`** — Deletes a tag; a missing tag is no error, the tag of dcdash
(`netbox.tag`) can't be deleted. Idempotent. Same permission. Input: `slug`. Output as above.

### Proxmox

**`proxmox.guest.start`** — Starts a guest and waits for the task; a running guest is left
alone. Idempotent. Needs `proxmox:<cluster>:<type>/<vmid>:operate`. Input: `cluster`, `type`,
`vmid`. Output: `node`, `changed`, `upid`.

**`proxmox.guest.stop`** — Stops a guest, or with `shutdown: true` shuts it down cleanly, and
waits for the task; a stopped guest is left alone. Idempotent. Same permission. Input:
`cluster`, `type`, `vmid`, `shutdown`. Output: `node`, `changed`, `upid`.

**`proxmox.guest.create`** — Creates a guest (clone, configure, grow the disk, write it to
NetBox if the cluster is mapped there) and returns when the creation has ended; DHCP
reservations and DNS records are added with their own actions, as `create-guest` does (see
[Creating guests](#creating-guests)). Needs provisioning on the cluster and `admin` on the new guest. Undo:
`proxmox.guest.delete` (stopping and purging it). `password` is a secret input.

| Input | Type | |
|---|---|---|
| `cluster`, `type` | string | `type`: `qemu` or `lxc` |
| `node` | string | The node; ignored for clones, which are created on the template's node |
| `vmid` | integer | Optional; default: the next free ID of the cluster's range |
| `name` | string | |
| `source` | string | VMs: `template` (clone `template`, `full` for a full clone), `iso` (`iso`, `osType`) or `empty` (`osType`; an empty disk, boots from the network first, for PXE) |
| `osTemplate` | string | Containers: the template volume |
| `cores`, `memory` | integer | `memory` in MiB |
| `disk`, `storage` | integer, string | Disk size in GiB (0 keeps the size of a template) and its storage |
| `networks` | list | `bridge`, `vlan`, `ipv4` (`dhcp` or an address with prefix length), `gateway4`, `ipv6` (`auto`, `dhcp` or an address), `gateway6`, `nameservers`, `searchDomain`, `mac` (empty: generated) |
| `user`, `password`, `sshKeys` | string | Cloud-init or container login |
| `start` | boolean | Start it after the creation |
| `description`, `tags`, `projects` | | Optional |

Output: `cluster`, `type`, `vmid`, `node`, `name`, `networks` (`name`, `mac`, `vlan`,
`addresses`), `netbox` (`ok`, `failed`, or missing if the cluster isn't written to NetBox).

**`proxmox.guest.delete`** — Deletes a stopped guest (with `stop: true` also a running one)
and removes it from NetBox; a missing guest is no error. Idempotent. Needs provisioning on the
cluster and `proxmox:<cluster>:<type>/<vmid>:admin`. Input: `cluster`, `type`, `vmid`, `stop`,
`purge` (also remove it from backup jobs, replication and HA). Output: `deleted`, `upid`,
`netbox`.

**`proxmox.guest.get`** — Reads a guest. Idempotent. Needs
`proxmox:<cluster>:<type>/<vmid>:read`. Input: `cluster`, `type`, `vmid`. Output: `cluster`,
`type`, `vmid`, `node`, `name`, `status`, `networks` (`name`, `mac`, `vlan`, `addresses`),
`projects`.

### Directories

**`directory.group.create`** — Creates a group in a container dcdash manages. Needs
`directory:<directory>:group/<name>:write`. Undo: `directory.group.delete`. Input:
`directory`, `ou` (distinguished name of the container), `name`, `description`, `mail`,
`scope` (`global`, `domainLocal` or `universal`; default `global`), `security`. Output:
`directory`, `name`, `dn`, `members`.

**`directory.group.delete`** — Deletes a group; a missing group is no error. Idempotent. Same
permission (`admin` for protected groups). Input: `directory`, `name`. Output: `deleted`.

**`directory.group.members`** — Adds members (account names of users, groups or computers)
to a group and removes others; members it has already (or doesn't have) are no error.
Idempotent. Needs `directory:<directory>:group/<name>:write`. Input: `directory`, `group`,
`add`, `remove`. Output: `directory`, `name`, `dn`, `members`.

## Creating guests

dcdash ships the workflow `create-guest` (`configs/workflows/create-guest.yaml`) with its start
form (`configs/forms/create-guest.yaml`); the packages install them into
`/etc/dcdash/workflows` and `/etc/dcdash/forms` as configuration files, so an upgrade doesn't
overwrite a changed file. It replaces the creation wizard of earlier versions. Its button
"Create" is in the slot `proxmox.cluster.toolbar`, shown to users with
`workflow:create-guest:instance:operate`; the Proxmox, DHCP and DNS permissions are checked
by the actions as before.

The form asks for:

- **Guest:** cluster, kind (VM from a template, VM from an ISO image, VM without image that
  boots from the network, container), node,
  template, ISO image or container template, name and an optional ID.
- **Resources:** CPU cores, memory, disk and storage.
- **Network:** a first network device with bridge, VLAN, IPv4 and IPv6 (none, DHCP, SLAAC or
  static with gateway), DNS servers and search domain, and an optional second device. VMs
  from an ISO image or without image get no IP settings; for a network installation, reserve
  the address with DHCP.
- **Login:** the cloud-init user (clones), the password and SSH keys (not for VMs from an ISO
  image or without image).
- **DHCP:** an optional reservation for the first device: server, subnet and address.
- **DNS:** an optional A or AAAA record for the reserved address (or the static IPv4 address)
  with the first label of the name in the chosen zone, and optionally the PTR record in a
  reverse zone.
- **Projects and start:** projects, tags, description, and whether to start the guest.

The workflow creates the guest stopped, adds the reservation and the records, and starts it.
If the reservation, a record or the start fails, it undoes the steps done so far (the
records, the reservation, the guest) and ends as "Undone"; if the creation itself fails, it
ends as "Not created".

A form is flat (ADR 0012): the shipped form has two network devices, one reservation and one
pair of records. To offer more, or other defaults, copy both files under a new name (for
example `create-guest-web.yaml`, with `form: create-guest-web`) and change the copy; give the
original no button by removing its `ui` entry, or remove its permission from the roles.

## Examples

`configs/examples` (in the release archive; the packages install it into
`/usr/share/doc/dcdash/examples`) has example workflows with their start forms. They are
not active: copy a workflow into `workflows.dir` and its form into `workflows.forms_dir`,
adapt it, check it with `dcdash workflow validate`, and give the users
`workflow:<name>:instance:operate`.

| Workflow | Button | What it does |
|---|---|---|
| `delete-guest` | The Delete button of a guest ("Delete with records", slot `proxmox.guest.delete`) | Reads the guest, deletes it (stopping it, and removing it from backup jobs, replication, HA and NetBox), then deletes the DNS records with the first label of its name in a zone, the PTR records in a reverse zone that point to that name, and the DHCP reservations of its MAC addresses in a subnet. The form asks for a confirmation. |
| `new-project` | "New project" on the page of a directory | Creates the security group `prj-<project>` in a container of the directory and adds members, creates the NetBox tag `<project>`, and creates the VLAN `prj-<project>` on a switch. If a step fails, the steps done so far are undone. |
| `onboard-hardware` | "Onboard device" on the page of a switch | Asks the switches every 30 seconds (for up to 30 minutes) until the device's MAC address is seen on an access port, puts the port into the VLAN of the device's purpose (server 10, printer 20, camera 40: change them in the file), reserves the address, adds the A record, and adds the address to a firewall alias. If a step after the port change fails, the steps done so far are undone, the port included. |

The examples show patterns that the reference above describes one by one:

- **Loops over a list** (`delete-guest`): there is no loop element, but a flow may lead back.
  A find action stores the list in a variable; a gateway takes the first entry while the list
  isn't empty, and the task that handles it sets the variable to the rest:

  ```yaml
  - id: records-left
    type: exclusiveGateway
    flows:
      - {when: "len(records) > 0", to: delete-record}
      - {to: with-ptr, default: true}
  - id: delete-record
    type: serviceTask
    action: dns.record.delete
    input: {provider: "${input.dnsProvider}", zone: "${input.dnsZone}", id: "${records[0].id}"}
    output: {records: "${records[1:]}"}
    next: records-left
  ```

  Every pass counts towards `workflows.max_steps`.
- **Waiting for a state** (`onboard-hardware`): `poll` repeats an idempotent action until its
  result says so; an error boundary event catches the timeout.
- **Values by a choice** (`onboard-hardware`): a map in an expression,
  `${{"server": 10, "camera": 40}[input.purpose]}`, instead of a gateway with one task per
  choice.
- **Undo on failure** (`new-project`, `onboard-hardware`): error boundary events on the later
  steps lead to a compensation throw event; the first step leads to an end of its own,
  because there is nothing to undo yet.

## Limits

| Limit | Value |
|---|---|
| Elements per file | 500 |
| Retries of a task | 10 |
| Timers, `after`, `poll.timeout` | 30 days |
| Instance variables | 1 MiB per instance |
| Expressions | 1000 nodes, a memory budget per evaluation |
| Running instances | `workflows.max_instances` (200), per user `workflows.max_instances_per_user` (10); the instances a workflow's triggers start (`workflow:<name>`) and those of an API token (`token:<name>`) count as one user each |
| Steps per instance | `workflows.max_steps` (1000) |
| Lifetime of an instance | `workflows.max_lifetime` (30 days) |
| Chains of events | `workflows.max_event_depth` (3) |
| Webhook request body | 1 MiB |
| API token lifetime | 366 days |

## Example

A new server gets a DHCP reservation and a DNS record; if the DNS record fails, the
reservation is undone.

```yaml
# /etc/dcdash/workflows/new-server.yaml
title: {en: Register a server, de: Server eintragen}
description: {en: DHCP reservation and DNS record for a new server}
input:
  type: object
  required: [name, mac, subnet, host]
  properties:
    name: {type: string, title: Host name, pattern: "^[a-z][a-z0-9-]*$"}
    mac: {type: string, title: MAC address}
    subnet: {type: string, title: Subnet, enum: ["192.0.2.0/24", "198.51.100.0/24"]}
    host: {type: integer, title: Host number, minimum: 10, maximum: 250}

elements:
  - {id: start, type: startEvent, next: reserve}

  - id: reserve
    type: serviceTask
    name: {en: Reserve the address, de: Adresse reservieren}
    action: dhcp.reservation.create
    input:
      server: kea4
      subnet: "${input.subnet}"
      identifierType: hw-address
      identifier: "${input.mac}"
      ipAddresses: ["${cidrHost(input.subnet, input.host)}"]
      hostname: "${input.name}"
    output: {address: "${result.ipAddresses[0]}"}
    retries: 3
    next: record

  - id: record
    type: serviceTask
    name: {en: Create the DNS record, de: DNS-Eintrag anlegen}
    action: dns.record.create
    input: {provider: cf, zone: example.net, name: "${input.name}", type: A, content: "${address}"}
    output: {record: "${result.id}"}
    next: done

  - {id: record-failed, type: boundaryEvent, attached_to: record, event: error, next: undo}
  - {id: undo, type: intermediateThrowEvent, compensate: true, next: rolled-back}

  - {id: done, type: endEvent}
  - {id: rolled-back, type: endEvent, name: {en: Undone, de: Rückgängig gemacht}}
```
