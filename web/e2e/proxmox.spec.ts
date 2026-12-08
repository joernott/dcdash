// SPDX-License-Identifier: GPL-3.0-or-later
// Proxmox module against the fake Proxmox API (test/pvefake, see server.sh):
// inventory, a power action with its task, a container terminal and a VNC console through
// the console websocket proxy. bob holds proxmox:*:*:console (no TOTP).
import { expect, test } from '@playwright/test'

import { expectAccessible } from './a11y'

test('inventory, power action, container terminal and VNC console', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()

  await page
    .getByRole('navigation', { name: 'Main navigation' })
    .getByRole('link', { name: 'Proxmox' })
    .click()
  await expect(page).toHaveURL(/\/proxmox\/lab$/)
  await expect(page.getByRole('heading', { name: 'pve1' })).toBeVisible()
  const guests = page.getByRole('table', { name: 'Virtual machines and containers' })
  await expect(guests.getByRole('row')).toHaveCount(5) // header + 3 guests + 1 template
  // No node shell without admin on the node.
  await expect(page.getByRole('link', { name: 'Shell' })).toHaveCount(0)
  await expectAccessible(page, 'Proxmox inventory')

  // Start the stopped VM and follow its task.
  const db = guests.getByRole('row', { name: /db/ })
  await db.getByRole('button', { name: 'Start' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Start' }).click()
  await expect(page.getByText('Done: db (102): Start')).toBeVisible()
  await expect(db.getByText('Running')).toBeVisible()
  await page.screenshot({ path: '../.e2e/screenshots/proxmox-light-en.png', fullPage: true })

  // Guest details.
  await guests.getByRole('link', { name: 'web' }).click()
  await expect(page.getByRole('heading', { name: 'web', level: 1 })).toBeVisible()
  await expectAccessible(page, 'Proxmox guest')
  await expect(page.getByRole('tab', { name: 'Overview', selected: true })).toBeVisible()
  await page.getByRole('tab', { name: 'Configuration' }).click()
  await expect(page.getByText('bridge=vmbr0')).toBeVisible()

  // Container terminal: the fake echoes the input.
  await page.goto('/proxmox/lab/lxc/200/console')
  await expect(page.getByText('Connected')).toBeVisible()
  await page.getByTestId('console-screen').click()
  await page.keyboard.type('hello dcdash')
  await expect(page.locator('.xterm-rows')).toContainText('hello dcdash')
  // The text box sends its text with escapes (task 21.3).
  await page.getByLabel('Text to send').fill(' via \\x41 box\\n')
  await page.getByRole('button', { name: 'Send', exact: true }).click()
  await expect(page.locator('.xterm-rows')).toContainText('hello dcdash via A box')
  await expectAccessible(page, 'Proxmox terminal')
  await page.screenshot({ path: '../.e2e/screenshots/proxmox-terminal.png' })

  // VNC console: the fake speaks a minimal RFB server with a gray screen. The
  // canvas must have a size (regression: it was 0x0 under a min-height).
  await page.goto('/proxmox/lab/qemu/101/console')
  await expect(page.getByText('Connected')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Send Ctrl+Alt+Del' })).toBeVisible()
  // VMs get the keys of the guest's keyboard layout.
  await page.getByLabel('Keyboard layout of the guest').selectOption('de')
  await page.getByLabel('Text to send').fill('root\\n')
  await page.getByRole('button', { name: 'Send', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeEnabled()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await expectAccessible(page, 'Proxmox VNC console')
  const canvas = page.getByTestId('console-screen').locator('canvas')
  await expect.poll(async () => (await canvas.boundingBox())?.height ?? 0).toBeGreaterThan(100)
  await page.screenshot({ path: '../.e2e/screenshots/proxmox-vnc.png' })
})
