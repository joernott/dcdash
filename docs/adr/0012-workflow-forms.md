# ADR 0012: Workflow forms

- Status: accepted
- Date: 2026-12-11
- Task: 25.1–25.9 (Sprint 25), building on [ADR 0011](0011-workflow-engine.md)

## Context

Workflows (ADR 0011) ask users for input in two places: when they start (the start
variables) and in user tasks, which wait for a person. Sprint 24 generated a simple start
form from the JSON Schema of the start variables and stopped user tasks with an incident.
Forms need more: labels in both languages, layout, conditions, validation rules, secret
fields, and selections filled from the systems dcdash manages (clusters, VLANs, switch
ports, ...), limited to what the user may see.

Vueform (MIT) renders forms from a schema and validates them in the browser. dcdash must not
trust the browser: the server checks every submitted form with the same rules.

## Decision

### Files

Forms are files `<name>.yaml` or `<name>.json` in `workflows.forms_dir` (default
`/etc/dcdash/forms`), read and reloaded like the workflows. A workflow names a form on its
start event or on a user task (`form: <name>`). `dcdash workflow validate` checks the forms
too, and the workflows against the fields of their forms.

```yaml
title: {en: Onboard hardware, de: Hardware anbinden}
elements:                    # Vueform schema: field name -> element, in order
  purpose:
    type: radiogroup
    label: {en: Purpose, de: Zweck}
    items: {server: {en: Server}, camera: {en: Camera, de: Kamera}}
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
  password:
    type: text
    input-type: password
    secret: true
```

The schema is a **subset of Vueform's**, so that the server can check it and the browser can
render it unchanged after translation:

- Elements: `text` (`input-type` text, email, password, number, url), `textarea`, `select`,
  `multiselect`, `tags`, `radiogroup`, `checkboxgroup`, `checkbox`, `toggle`, `date`,
  `hidden`, `static` (text or headings without a value). No nesting, files or custom
  components: a form is a flat list of fields, and each field becomes one variable.
- Element fields: `type`, `label`, `info`, `description`, `placeholder`, `default`, `rules`,
  `items`, `input-type`, `conditions`, `columns`, `disabled`, `secret`, `content` (static),
  `tag` (static). Unknown fields are errors.
- Texts (`label`, `info`, `description`, `placeholder`, `content`, item labels) are strings
  or `{en, de}`; the browser shows the user's language.
- Rules (Vueform's names and meaning): `required`, `nullable`, `min`, `max`, `between`,
  `size`, `integer`, `numeric`, `boolean`, `accepted`, `email`, `url`, `ip`, `ipv4`, `ipv6`,
  `uuid`, `alpha`, `alpha_num`, `alpha_dash`, `digits`, `in`, `not_in`, `regex`, `not_regex`,
  `same`, `different`, and dcdash's own `mac`, `cidr` and `hostname`, which are added to
  Vueform too. Regular expressions must compile in Go (RE2) and in JavaScript.
- Conditions: `[[field, value]]` or `[[field, operator, value]]` with `=`, `!=`, `in`,
  `not_in`, `empty`, `not_empty`; all of them must hold. A hidden field is neither validated
  nor submitted.
- `default`: a value, or for user tasks a template with expressions over the instance
  (`"${port.name}"`), evaluated when the task is shown.

### Data sources

`items: {source: <name>, params: {<param>: <field>}}` fills a selection from
`GET /api/v1/form-sources/{source}?<param>=<value>`, which returns `[{value, label}]` with
the user's permissions: a user who can't read a cluster doesn't see it. `params` name other
fields of the form; when one changes, the browser loads the options again (dependent fields).
Each module registers its sources: Proxmox (clusters, nodes, templates, storages, bridges),
NetBox (VLANs, prefixes), DNS (providers, zones), DHCP (servers, subnets), directories
(directories, groups), projects, switches (switches, ports) and firewalls (firewalls,
aliases). On submit, the server loads the options again and refuses a value that isn't one
of them.

### Values and secrets

A start form fills the start variables (`input`); a user task sets instance variables, one
per field. Fields with `secret: true` are encrypted like secret start variables (24.9.1):
kept encrypted in the database, shown as `[secret]`, deleted when the instance ends. They are
meant to be passed to action inputs. The fields of a workflow's forms are the variables its
expressions may use, so unknown names are errors again (they were accepted with forms in
24.4).

### User tasks

A user task waits for the user who started the instance (decision W4). The workflows page
lists the open tasks of the user, so that a task can be completed after the browser was
closed. Submitting validates the values (rules, conditions, data sources), sets the
variables, writes the audit entry `workflow.task.complete` without secret values, and
continues the instance. Boundary events work as on service tasks: a timer can end the wait.

### Browser

Vueform is loaded only with the pages that show forms. Its own theme (plain CSS with a
`.dark` variant) is used with its colors mapped to dcdash's theme tokens, because its
Tailwind theme is a Tailwind 3 plugin and dcdash uses Tailwind 4. Its messages come in
English and German from its own locales; nothing is loaded from external URLs.

Designers with `workflow:*:definition:read` can preview a form with live data sources and
test the server-side validation without starting a workflow. Since Sprint 28 this is the
form editor (see the amendment below).

## Consequences

- Validation exists twice (Vueform and Go). The rule list is closed, and tests run the same
  cases through both, so that they don't drift.
- A form is flat; grouped or repeated input (several network devices) needs several fields
  or several tasks.
- Vueform adds several hundred kilobytes to the bundle, loaded only on form pages.

## Amendment: form editor (Sprint 28, 2026-12-12)

The form preview became a form editor: a code editor (CodeMirror 6) on the left, the form on
the right, checked while typing with the problems at their lines. It is a design tool like
the workflow editor (ADR 0011, amendment of Sprint 28): the files in `workflows.forms_dir`
remain the only source; nothing is stored on the server, the draft stays in the browser and
is downloaded or copied. Designers can open the file of a loaded form
(`GET /api/v1/workflow-editor/forms/{name}`), which needs `workflow:*:definition:read` like
the preview.
