# ADR 0011: Workflow engine

- Status: accepted
- Date: 2026-12-11
- Task: 24.2 (design draft and decisions W1–W9 in the
  [implementation plan](../implementation-plan.md#workflows--design-draft-sprints-2427));
  amended by task 24.5 (polling, see the end)

## Context

dcdash connects several systems in one task. The creation of a guest, for example, also
creates its NetBox entry, DHCP reservations and DNS records. This is hard-coded: the
creation job (`internal/proxmox/jobs.go`) is a fixed list of steps that is kept in memory and
lost on a restart.

Administrators should define such processes themselves, as BPMN workflows in YAML or JSON
files, using the actions that dcdash offers, with forms (Vueform, Sprint 25) that ask the
user for input. A workflow can wait for a form for days, so its state must survive a
restart. Workflows start by hand, from buttons on the module pages, by schedule, by API call
or by dcdash events (Sprint 27).

## Decision

### Engine

dcdash gets its own engine in `internal/workflow` for a subset of BPMN 2.0: the BPMN element
names and their semantics (tokens, gateways, boundary events, compensation), written in a
YAML/JSON notation instead of BPMN XML.

| Option | Why not |
|---|---|
| `nitram509/lib-bpmn-engine` (Go, MIT) | Beta, breaking changes expected; in memory only, no persistence; reads BPMN XML only |
| Camunda 8 / Zeebe, Flowable | Java services with their own database; breaks the single binary and the airgapped installation |
| Temporal | Workflows are Go code, not files; needs its own server and database |
| Argo Workflows, Tekton | Kubernetes only |

The subset is small enough to implement and test completely (about the size of the
provisioning code), and it fits dcdash's permission and audit model.

### Notation

One file per workflow in `workflows.dir` (default `/etc/dcdash/workflows`), named
`<name>.yaml` or `<name>.json`; the name (lower-case letters, digits, `-`) is the file name.
As with projects (ADR 0007), dcdash reads the directory at startup and every
`workflows.reload_interval`, never writes it, skips invalid files and reports them in the log
and on the overview page. Unknown fields are errors. A JSON Schema of the format is published
in `docs/` for editors; `dcdash workflow validate [file...]` checks files without a running
dcdash.

A shortened example, the onboarding of new hardware (W8):

```yaml
title: {en: Onboard new hardware, de: Neue Hardware anbinden}
description: {en: Connects a device to its VLAN and firewall aliases}

input:                     # start variables (JSON Schema), from the start form or a trigger
  type: object
  required: [mac, purpose]
  properties:
    mac: {type: string, format: mac}
    purpose: {type: string, enum: [server, printer, camera]}

ui:                        # buttons on module pages (Sprint 26)
  - slot: switches.port.actions
    label: {en: Onboard device, de: Gerät anbinden}
    icon: plus

elements:
  - id: start
    type: startEvent
    form: onboard-hardware # optional start form (Sprint 25)
    next: find-port

  - id: find-port
    type: serviceTask
    action: switch.mac.find
    input: {mac: "${input.mac}"}
    output: {port: "${result.accessPort}"}  # copied into the instance variables
    next: by-purpose

  - id: by-purpose
    type: exclusiveGateway
    flows:
      - {when: 'input.purpose == "camera"', to: camera-vlan}
      - {to: server-vlan, default: true}

  - id: camera-vlan
    type: serviceTask
    action: switch.port.configure
    input: {switch: "${port.switch}", port: "${port.name}", accessVlan: 40}
    compensation: reset-port         # undo task, runs only if compensation is thrown
    next: alias
  # ... server-vlan, reset-port, alias (firewall.alias.add) with an error boundary event
  #     that throws compensation, and the end event

  - id: done
    type: endEvent
```

The final list of actions with their inputs and outputs is in `docs/workflows.md` (24.12).

### Elements

| Element | Meaning |
|---|---|
| `startEvent` | Exactly one; optional start form |
| `endEvent` | Ends its token; the instance ends when no token is left. `terminate: true` ends all tokens |
| `serviceTask` | Runs an action of the registry; `input` and `output` mappings; `retries`, `timeout`; `poll` repeats the action until a condition on its result holds |
| `userTask` | Shows a form to the user who started the instance and waits (Sprint 25) |
| `exclusiveGateway` | First flow whose `when` is true, otherwise the `default` flow; no match is an incident |
| `parallelGateway` | Several `next` forks the token; as a join (several incoming flows) it waits for all |
| `intermediateTimerEvent` | Waits a duration (`wait: 5m`) |
| `boundaryEvent` | On a task: `error` (with an optional error code) or `timer` (interrupting) |
| `intermediateThrowEvent` | `compensate: true` throws compensation (see below) |
| `callActivity` | Runs another workflow as a child instance with its own `input` and `output` |

The sequence flows are written on their source (`next`, `flows`) instead of as separate
elements; dcdash builds the graph from them. Loops are allowed (polling, retries), limited by
the step limit.

### Expressions

[expr-lang/expr](https://github.com/expr-lang/expr) (MIT) evaluates conditions and mappings.
A string that is exactly one `${...}` keeps the type of its value; other strings with
`${...}` are interpolated. Conditions (`when`, `poll.until`) are plain expressions.

- Variables: `input` (start variables), `vars` (instance variables, also as top-level names),
  `result` (the output of the current action, in `output` mappings), `context` (the page
  context of a UI slot), `starter` (user name, display name), `instance` (ID, start time).
- Functions: only expr's built-ins and a fixed set documented in `workflows.md` (for
  example `cidrHost`, `ipFamily`, `reverseName`, `lower`, `now`). No access to files, the
  network or Go methods.
- Every expression is compiled when the file is loaded (errors name file and element) and
  runs with expr's node and memory budget.

### Variables and secrets

Variables are JSON values, at most 1 MiB per instance. Form fields and action outputs marked
`secret` (passwords, keys) are encrypted with the vault keyring (3.2), with the instance ID as
additional data. They may only be passed to action inputs: the API, the history, the audit log
and the log show them as `[secret]`, and they are deleted when the instance ends.

### Versions

When an instance starts, dcdash stores the definition by its SHA-256 hash in the database. The
instance runs with this version to its end, even if the file changes or is removed. A changed
file only affects new instances. The instance page shows the version (hash and file
modification time).

### Persistence and execution

SQLite tables (migration `0007_workflows.sql`): `workflow_definitions` (hash, name, content),
`workflow_instances` (with the start and instance variables and the completed tasks for
compensation as JSON), `workflow_tokens` (position and state of every token, with its
incident) and `workflow_history` (every element entered and left, with result and error).
Each change of an instance is one transaction.

- A runner in the backend advances the tokens. State is committed before an action starts
  and after it ends, so actions run at least once.
- After a restart, waiting tokens (user tasks, timers) continue. A service task that was
  running is started again only if its action is marked idempotent; otherwise the token
  stops with an incident `interrupted`, because the action may or may not have happened.
- **Incidents:** a failed action without an error path, an exclusive gateway without a
  matching flow, an exceeded limit. The instance waits; the starter or an administrator can
  **retry** the element (after fixing the cause) or **cancel** the instance. Nothing is
  skipped silently.
- **Limits** (configurable): running instances per user (default 10) and in total (200),
  steps per instance (1000), lifetime of an instance (30 days, then an incident), the
  action's own timeout.
- Ended instances and their history are kept for `workflows.retention` (default 90 days);
  the audit log keeps its own entries.

### Actions

Modules register their actions in a registry (W1); there is no generic access to the HTTP API.

```go
type Action struct {
    ID         string             // "dns.record.create"
    Input      *jsonschema.Schema // checked before the run
    Output     *jsonschema.Schema
    Permission func(in Input) rbac.Permission // checked for the instance's subject
    Audit      string             // audit action, e.g. "dns.record.create"
    Idempotent bool               // may run again after a restart
    Undo       string             // ID of the compensating action, if any
    Run        func(ctx context.Context, rc RunContext, in Input) (Output, error)
}
```

`RunContext` carries the subject, the instance ID (in every audit entry as `workflowInstance`)
and a progress callback (Proxmox task UPIDs). The HTTP handlers of the modules are changed to
call the same code, so permission checks and audit entries exist once. Long-running actions
(guest creation) return when their Proxmox task has ended. Errors carry a code
(`not_found`, `conflict`, `forbidden`, `backend`) that error boundary events can match.

### Identity

- **Started by a user:** the instance runs as this user. Before every action the permission is
  checked with the user's current roles: dcdash resolves the user's groups again with the
  service account of `auth.ldap` (as at login, 3.4) when the instance resumes after waiting
  and at most every 5 minutes, and maps them with the current role configuration. A user
  who lost a role, or who no longer exists, gets a `forbidden` incident. The break-glass
  account keeps `root`. If the directory can't be reached, the action waits and retries.
- **Started by a trigger** (W9, Sprint 27): the definition names a `run_as` role; the actor in
  the audit log is `workflow:<name>` with the source `system`. Such workflows can't contain
  user tasks.
- **Started with an API token** (amended in Sprint 27, task 27.3): a token is a service
  account. It is bound to a role (not `root`) and to the workflows it may start; the
  instance runs as the token's role with the actor `token:<name>` and the source `token`,
  not as the workflow's `run_as`. So one workflow can be started by several tokens with
  different permissions, and `run_as` stays the identity of schedules, webhooks and events.
  Workflows with user tasks can't be started with a token. The token is checked again before
  every action: a revoked or expired token stops its instances with `forbidden`.
- A started instance doesn't grant anything: a workflow can only do what its subject may do.

### Triggers (amended in Sprint 27)

- **Schedules** (27.2): five-field cron expressions with a time zone, planned when dcdash
  starts or the file changes; missed runs aren't repeated; no overlap unless allowed.
- **Webhooks** (27.4): the secrets are in the configuration (`workflows.webhooks`, type
  secret), not in the workflow files, which users with `definition:read` see. A request is
  authenticated by the HMAC of its body (NetBox's format by default); one webhook can start
  several workflows, each with a condition over the payload. There is no replay protection:
  the senders (NetBox) don't sign a time.
- **Events** (27.5): successful audit entries are the events, so every action that is
  audited can trigger a workflow without a separate event model. They are delivered in
  memory, in order, at most once; a workflow that must not miss anything adds a schedule.
  The instance that caused an entry is in its details; the depth of a chain is kept in the
  starter and limited by `workflows.max_event_depth`.

### Compensation

As decided in W7, the designer decides. An action can name an undo action (`dns.record.create`
→ `dns.record.delete`), whose input is the original input and output. A task can name its
compensation task (`compensation:`). An `intermediateThrowEvent` with `compensate: true`, usually
after an error boundary event, runs the compensation of every completed task of the instance
(or of one task, `task:`), in reverse order. Nothing is undone implicitly. A failed compensation
is an incident.

### Permissions and audit

| Permission | Grants |
|---|---|
| `workflow:<name>:definition:read` | See the workflow, its definition and diagram |
| `workflow:<name>:instance:operate` | Start it; see, continue, retry and cancel own instances |
| `workflow:<name>:instance:admin` | See, retry and cancel all instances of the workflow |

`*` as name covers all workflows. Audit: `workflow.start`, `workflow.end` (result), `workflow.task.complete`
(user tasks, without secret values), `workflow.incident`, `workflow.retry`, `workflow.cancel`.
The actions write their own entries as before, with the instance ID in the details.

## Consequences

- Every action used by workflows needs an adapter in the registry; the existing handlers are
  refactored to use it. Sprint 24 covers the actions of guest creation and hardware onboarding,
  Sprint 26 the remaining modules.
- The hard-coded creation job stays until the `create-guest` workflow replaces it (26.2).
- The LDAP group lookup adds directory queries for running instances (at most one per user
  every 5 minutes).
- New Go dependencies: `expr-lang/expr` (MIT) and a JSON Schema validator
  (`santhosh-tekuri/jsonschema`, Apache 2.0), both compatible with the GPLv3; for the
  schedules of Sprint 27 the cron parser `robfig/cron/v3` (MIT), whose scheduler isn't
  used. The binary embeds the time zone database (`time/tzdata`) for the container image.
- BPMN tools can't open the files; the diagram is drawn by dcdash (W6, 26.4).

## Amendment: polling (task 24.5, 2026-12-11)

The first version let a timer event poll a condition (`until`, `every`, `timeout`). Such a
condition can never change: it only sees the instance variables, which nothing updates while
the timer waits, and expressions can't query a backend. Polling needs an action that runs
again, so it belongs to the service task:

```yaml
- id: wait-link
  type: serviceTask
  action: switch.port.get
  input: {switch: "${port.switch}", port: "${port.name}"}
  poll: {until: result.up, every: 10s, timeout: 5m}
```

- The action runs, then `poll.until` is evaluated with its `result`. If it is false, the action
  runs again after `every` (at least 1 s); the `output` mapping uses the last result.
- After `poll.timeout` the task fails with the error code `timeout`, which an error boundary
  event can catch. `timeout` and `retries` of the task still apply to each run of the action.
- Only actions marked idempotent can be polled; the loader checks it (24.5).
- A timer event only waits (`wait`).

## Amendment: workflow editor (Sprint 28, 2026-12-12)

Designers asked for a graphical editor. dcdash gets a workflow editor that keeps the files as
the source (decision W1 stands):

- **A design tool, no storage.** The editor shows the YAML on the left and the diagram on the
  right; it validates, and the result is downloaded or copied into `workflows.dir`. Saving
  through dcdash would need versioning, permissions for writing files, an audit of changes
  and conflict handling with deployments that manage the directory (configuration
  management, Git); the files remain the only source, as before.
- **Text first.** The text is the model: the element palette and the dialogs write YAML into
  the text, and choosing an element in the diagram selects its text. There is no separate
  graph model that could drift from the file. A replaced element loses comments inside it.
- **One check.** `POST /api/v1/workflow-editor/check` runs the published JSON schema and the
  checks of the loader on the draft (with the loaded workflows for called workflows) and
  returns the problems with lines and the diagram of W6, so that the editor reports exactly
  what loading the file would report.
- **Permissions.** The editor, its check and its catalog need `workflow:*:definition:read`;
  they change nothing and aren't audited.
- **Dependencies.** CodeMirror 6 (MIT) as the code editor and `yaml` (ISC) to find the
  elements in the text; both are bundled and loaded only with the editors.
