// SPDX-License-Identifier: GPL-3.0-or-later
// Workflows (tasks 24.11 and 25.9) against the fakes: e2e-dns (a file of server.sh) adds an A
// record in the Cloudflare fake; e2e-forms does it with a start form and a user task whose
// options come from data sources. bob may start both, see his own instances and preview
// forms.
import { createHmac } from 'node:crypto'

import { expect, request, test, type Page } from '@playwright/test'

import { expectAccessible } from './a11y'

test('workflows: start, follow, cancel', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()

  await page
    .getByRole('navigation', { name: 'Main navigation' })
    .getByRole('link', { name: 'Workflows' })
    .click()
  const workflows = page.getByRole('table', { name: 'Workflows' })
  await expect(workflows).toContainText('Add a DNS record')
  await expectAccessible(page, 'Workflows')

  // The definition: the diagram and the file (task 26.4).
  await workflows
    .getByRole('row', { name: /Add a DNS record/ })
    .getByRole('link', { name: 'Definition' })
    .click()
  await expect(page.getByRole('heading', { name: 'Add a DNS record', level: 1 })).toBeVisible()
  await expect(page.locator('svg[data-drawing] [data-element="create"]')).toBeVisible()
  await expect(page.getByText('dns.record.create').last()).toBeVisible()
  await expectAccessible(page, 'Workflow definition')
  await page.screenshot({ path: '../.e2e/screenshots/workflow-definition.png', fullPage: true })
  await page.getByRole('button', { name: 'List' }).click()
  await expect(page.getByRole('table', { name: 'List' })).toContainText('Service task')
  await expectAccessible(page, 'Workflow definition list')
  await page.goBack()

  // Start it with the form generated from the input schema.
  await workflows
    .getByRole('row', { name: /Add a DNS record/ })
    .getByRole('link', { name: 'Start' })
    .click()
  await expect(page.getByRole('heading', { name: 'Start Add a DNS record' })).toBeVisible()
  await page.getByLabel('Host name').fill('wf-e2e')
  await page.getByLabel('IPv4 address').fill('192.0.2.77')
  await page.getByLabel('Note').fill('not shown')
  await expectAccessible(page, 'Start workflow')
  await page.getByRole('button', { name: 'Start' }).click()

  // The instance page follows the instance until it ends.
  await expect(page.getByRole('heading', { name: 'Add a DNS record', level: 1 })).toBeVisible()
  await expect(page.getByText('Completed', { exact: true }).first()).toBeVisible({
    timeout: 15_000,
  })
  await expect(page.getByText('"note": "[secret]"')).toBeVisible()
  await expect(page.getByText('"record":')).toBeVisible()
  await expect(page.getByRole('table', { name: 'History' })).toContainText('create')
  await expectAccessible(page, 'Workflow instance')
  await page.screenshot({ path: '../.e2e/screenshots/workflow-instance.png', fullPage: true })
  // The diagram shows what the instance did.
  await expect(page.locator('svg[data-drawing] [data-element="create"]')).toHaveAttribute(
    'data-state',
    'done',
  )

  // Paths with a dot are files for the server: open the zone from the list.
  await page.goto('/dns')
  await page
    .getByRole('table', { name: 'Zones of cf' })
    .getByRole('link', { name: 'example.net' })
    .click()
  await expect(page.getByRole('table', { name: 'Records' })).toContainText('192.0.2.77')

  // An invalid address: the action fails, the instance has an incident; bob cancels it.
  await page.goto('/workflows/e2e-dns/start')
  await page.getByLabel('Host name').fill('wf-bad')
  await page.getByLabel('IPv4 address').fill('not-an-address')
  await page.getByRole('button', { name: 'Start' }).click()
  await expect(page.getByText('Incident', { exact: true }).first()).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole('table', { name: 'Current steps' })).toContainText('invalid')
  await page.getByRole('button', { name: 'Cancel instance' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel instance' }).click()
  await expect(page.getByText('The instance was canceled.')).toBeVisible()
  await expect(page.getByText('Canceled', { exact: true }).first()).toBeVisible()

  // Both instances are in the list.
  await page.goto('/workflows')
  const instances = page.getByRole('table', { name: 'Instances' })
  // Other specs (the creation of a guest) leave instances of other workflows.
  await expect(instances.getByRole('row', { name: /Add a DNS record/ })).toHaveCount(2)
  await expect(instances).toContainText('Completed')
  await expect(instances).toContainText('Canceled')
})

test('workflows: a webhook starts a workflow', async ({ page, baseURL }) => {
  const hook = await request.newContext({ baseURL, ignoreHTTPSErrors: true })
  const send = (body: string, signature: string) =>
    hook.post('/api/v1/webhooks/e2e', {
      headers: { 'Content-Type': 'application/json', 'X-Hook-Signature': signature },
      data: body,
    })
  const sign = (body: string) =>
    createHmac('sha512', 'e2e-webhook-secret-test-only').update(body).digest('hex')

  const created = JSON.stringify({ event: 'created', name: 'from-e2e' })
  let res = await send(created, sign(created))
  expect(res.status()).toBe(202)
  const result = await res.json()
  expect(result.started).toHaveLength(1)
  expect(result.started[0].workflow).toBe('e2e-hook')
  const updated = JSON.stringify({ event: 'updated', name: 'from-e2e' })
  res = await send(updated, sign(updated))
  expect((await res.json()).started).toHaveLength(0)
  res = await send(created, sign(updated))
  expect(res.status()).toBe(401)
  await hook.dispose()

  // bob may read every definition: the workflow shows its trigger with the last run.
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()
  await page
    .getByRole('navigation', { name: 'Main navigation' })
    .getByRole('link', { name: 'Workflows' })
    .click()
  const row = page
    .getByRole('table', { name: 'Workflows' })
    .getByRole('row', { name: /Webhook receiver/ })
  await expect(row.locator('[data-trigger="webhook"]')).toContainText('Webhook e2e')
  await expect(row.locator('[data-trigger="webhook"]')).toContainText(
    'if payload.event == "created"',
  )
  await expect(row.locator('[data-trigger="webhook"]')).not.toContainText('never')
  await expectAccessible(page, 'Workflows with a webhook')
})

/** Chooses an option of a Vueform select (a searchable combobox). */
async function choose(page: Page, label: string, option: string | RegExp) {
  await page.getByRole('combobox', { name: label }).click()
  await page.getByRole('option', { name: option }).first().click()
}

test('workflows: start form, user task with data sources, form editor', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()

  // The start form replaces the generated one; it has every kind of element (25.1.1).
  await page.goto('/workflows')
  await page
    .getByRole('table', { name: 'Workflows' })
    .getByRole('row', { name: /Register a host/ })
    .getByRole('link', { name: 'Start' })
    .click()
  await expect(page.getByRole('heading', { name: 'Start Register a host' })).toBeVisible()
  await expect(page.getByLabel('Host name')).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole('heading', { name: 'The host', level: 2 })).toBeVisible()
  await expectAccessible(page, 'Start form')
  await page.getByLabel('Host name').fill('wf-form')
  await choose(page, 'Zone', 'example.net') // dns.zones of the hidden provider cf
  await page.getByLabel('The host may be registered').check()
  await page.getByRole('button', { name: 'Start' }).click()

  // The instance waits for the user task; My open tasks on the workflows page lists it.
  await expect(page.getByRole('heading', { name: 'Register a host', level: 1 })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Fill in the form' })).toBeVisible({
    timeout: 15_000,
  })
  await page.goto('/workflows')
  await page
    .getByRole('table', { name: 'My open tasks' })
    .getByRole('link', { name: 'Choose the port' })
    .click()
  await expect(
    page.getByRole('heading', { name: 'Choose the port – Register a host' }),
  ).toBeVisible()
  await expect(page.getByRole('combobox', { name: 'Switch' })).toBeVisible({ timeout: 15_000 })
  // The ports are loaded when a switch is chosen.
  await expect(page.getByRole('combobox', { name: 'Port' })).toBeHidden()
  await choose(page, 'Switch', 'sw1')
  await choose(page, 'Port', /^1\/1\/5/)
  await page.getByLabel('PIN').fill('12')
  await page.getByRole('button', { name: 'Submit' }).click()
  await expect(page.getByText(/4 digits/)).toBeVisible() // the browser checks first
  await page.getByLabel('PIN').fill('4711')
  await expectAccessible(page, 'User task form')
  await page.getByRole('button', { name: 'Submit' }).click()
  await expect(page.getByText('The task is completed; the workflow continues.')).toBeVisible()

  await expect(page.getByText('Completed', { exact: true }).first()).toBeVisible({
    timeout: 15_000,
  })
  await expect(page.getByText('"pin": "[secret]"')).toBeVisible()
  await expect(page.getByText('"port": "1/1/5"')).toBeVisible()
  await expect(page.getByText('"zone": "example.net"')).toBeVisible()
  await page.screenshot({ path: '../.e2e/screenshots/workflow-forms.png', fullPage: true })

  // Designers write a form in the form editor and check values on the server (task 28.6).
  await page.goto('/workflows')
  await page.getByRole('link', { name: 'Form editor' }).click()
  await expect(page.getByRole('heading', { name: 'Form editor', level: 1 })).toBeVisible()
  await expect(page.getByLabel('Host name', { exact: true })).toBeVisible({ timeout: 15_000 })
  await expect(page.locator('[data-check-status]')).toHaveText('The file is valid.')
  await page.getByLabel('Host name', { exact: true }).fill('web1')
  await page.getByRole('button', { name: 'Check' }).click()
  await expect(page.locator('[data-checked]')).toContainText('The values are valid.')
  await expect(page.locator('[data-checked]')).toContainText('"host": "web1"')
  await expectAccessible(page, 'Form editor')
})

test('workflows: designers edit a workflow in the workflow editor', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()
  await page.goto('/workflows')
  await page.getByRole('link', { name: 'Workflow editor' }).click()
  await expect(page.getByRole('heading', { name: 'Workflow editor', level: 1 })).toBeVisible()
  // The server checks the draft against the schema and draws its diagram.
  await expect(page.locator('[data-check-status]')).toHaveText('The file is valid.')
  await expect(page.locator('svg[data-drawing] [data-element]')).toHaveCount(2)

  // An element of the diagram opens its dialog; Apply writes it into the text.
  await page.locator('[data-element="end"]').click()
  const dialog = page.getByRole('dialog', { name: 'Edit: End event' })
  await expect(dialog).toBeVisible()
  await dialog.getByLabel('Name (English)').fill('Done')
  await expectAccessible(page, 'Workflow editor dialog')
  await dialog.getByRole('button', { name: 'Apply' }).click()
  await expect(page.locator('.cm-content')).toContainText('{id: end, type: endEvent, name: Done}')
  await expect(page.locator('[data-check-status]')).toHaveText('The file is valid.')

  // A service task with an unknown action is reported with its line.
  await page.getByRole('button', { name: 'Service task' }).click()
  const insert = page.getByRole('dialog', { name: 'New: Service task' })
  await insert.getByLabel('Action').selectOption({ index: 1 })
  await insert.getByLabel('Next elements').fill('missing')
  await insert.getByRole('button', { name: 'Insert' }).click()
  await expect(page.locator('[data-check-status]')).toHaveText(/problem/)
  await expect(page.getByText('missing')).not.toHaveCount(0)
  await page.screenshot({ path: '../.e2e/screenshots/workflow-editor.png', fullPage: true })
  await expectAccessible(page, 'Workflow editor')
})
