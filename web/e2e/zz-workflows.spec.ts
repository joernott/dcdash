// SPDX-License-Identifier: GPL-3.0-or-later
// Workflows (task 24.11) against the fakes: e2e-dns (a file of server.sh) adds an A record in
// the Cloudflare fake. bob may start it and see his own instances.
import { expect, test } from '@playwright/test'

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

  // Start it with the form generated from the input schema.
  await workflows.getByRole('link', { name: 'Start' }).click()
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
  await expect(instances.getByRole('row')).toHaveCount(3) // header + 2
  await expect(instances).toContainText('Completed')
  await expect(instances).toContainText('Canceled')
})
