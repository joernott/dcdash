// SPDX-License-Identifier: GPL-3.0-or-later
// The switch pages against the switch fake (test/cxfake, see server.sh), whose device is in
// the NetBox fake: bob may read sw1, change port 1/1/5 and VLANs from 4000 (role
// switch-operator) and assign projects (role netbox-user).
import { readFile } from 'node:fs/promises'

import { expect, test } from '@playwright/test'

import { expectAccessible } from './a11y'

test('switch ports, VLANs, projects and MAC search', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()
  await expect(page.getByText('6000 24G 4SFP Swch sw-e2e, AOS-CX PL.10.08.1010')).toBeVisible()

  await page.getByRole('link', { name: 'Switches', exact: true }).click()
  // No redirect to the first switch: the overview of all switches, without tabs.
  await expect(page).toHaveURL(/\/switches$/)
  await expect(page.getByRole('tablist')).toHaveCount(0)
  // The overview: sw1 like its front panel, in a box of its own (task 21.1).
  const overview = page.getByRole('table', { name: 'Front panel of sw1' })
  await expect(overview.getByRole('link', { name: 'sw1', exact: true })).toBeVisible()
  // The same UI and SSH buttons as on the overview page; the UI opens a new tab.
  await expect(
    overview.getByRole('link', { name: /Open the web interface of sw1/ }),
  ).toHaveAttribute('target', '_blank')
  await expect(overview.getByText('1/1/2: Up, VLAN 10, app1')).toBeAttached()
  // The configuration of the fake is not saved yet (task 21.2).
  const unsaved = /The running configuration of sw1 is not saved/
  await expect(overview.getByRole('img', { name: unsaved })).toBeVisible()
  await expectAccessible(page, 'Switch overview')
  await page.screenshot({ path: '../.e2e/screenshots/switches-overview.png', fullPage: true })
  // The device search is on the overview, next to the filter.
  await page.getByLabel('MAC address').fill('bc:24:11:00:00:01')
  await page.getByRole('button', { name: 'Search' }).click()
  const hits = page.getByRole('table', { name: 'Find a device' })
  await expect(hits.getByRole('row').filter({ hasText: '1/1/2' })).toContainText('Connected here')
  await expectAccessible(page, 'MAC search')

  // The dependency tree (task 21.6): sw1 alone, the devices on its ports with the address
  // from its ARP table; the uplink to core-sw, which dcdash doesn't know, shows its neighbor.
  await page.getByRole('button', { name: 'Dependency tree' }).click()
  await expect(page).toHaveURL(/\/switches-tree$/)
  await expect(page.getByRole('heading', { name: 'Dependency tree of the switches' })).toBeVisible()
  // The graph (task 22.1) first: the device with its address, a port that closes.
  const graph = page.getByRole('group', { name: 'Graph of the dependency tree' })
  const leaf = graph.locator('[data-node="p:sw1:1/1/2:bc:24:11:00:00:01|"]')
  await expect(leaf).toContainText('192.0.2.10')
  const port = graph.locator('[data-node="p:sw1:1/1/2"] [role="button"]')
  await expect(port).toHaveAttribute('aria-expanded', 'true')
  await port.click()
  await expect(leaf).toHaveCount(0)
  await port.press('Enter')
  await expect(leaf).toBeVisible()
  // The display modes (task 23.3): one toggle for all devices, and the switches only.
  const devices = page.getByRole('button', { name: 'Show all devices' })
  await devices.click()
  await page.getByRole('button', { name: 'Hide all devices' }).click()
  await expect(leaf).toHaveCount(0)
  await expect(devices).toBeVisible()
  await devices.click()
  await expect(leaf).toBeVisible()
  await page.getByRole('button', { name: 'Switches only' }).click()
  await expect(leaf).toHaveCount(0)
  await expect(graph.locator('[data-kind="switch"]').first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Hide all devices' })).toBeDisabled()
  await page.getByRole('button', { name: 'Switches and devices' }).click()
  await expect(leaf).toBeVisible()
  // The graph as a PNG image and in full screen (task 23.4).
  const pngDownload = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Download as PNG image' }).click()
  const png = await pngDownload
  expect(png.suggestedFilename()).toMatch(/^switch-tree-\d{4}-\d{2}-\d{2}\.png$/)
  const bytes = await readFile((await png.path())!)
  expect(bytes.subarray(1, 4).toString()).toBe('PNG')
  expect(bytes.length).toBeGreaterThan(2000)
  await png.saveAs('../.e2e/screenshots/switches-tree-download.png')
  await page.getByRole('button', { name: 'Full screen' }).click()
  await expect(page.getByRole('button', { name: 'Exit full screen' })).toBeVisible()
  expect(await page.evaluate(() => !!document.fullscreenElement)).toBe(true)
  await page.screenshot({ path: '../.e2e/screenshots/switches-tree-fullscreen.png' })
  await page.getByRole('button', { name: 'Exit full screen' }).click()
  await expect(page.getByRole('button', { name: 'Full screen' })).toBeVisible()
  await expectAccessible(page, 'Switch dependency graph')
  await page.screenshot({ path: '../.e2e/screenshots/switches-tree-graph.png', fullPage: true })
  await page.getByRole('tab', { name: 'List' }).click()
  const tree = page.getByRole('region', { name: 'sw1' })
  const app1 = tree.getByRole('table', { name: 'Devices on sw1 port 1/1/2' })
  await expect(app1.getByRole('row').filter({ hasText: 'bc:24:11:00:00:01' })).toContainText(
    '192.0.2.10',
  )
  await expect(tree.getByText('LLDP: core-sw').first()).toBeVisible()
  await page.getByLabel('Filter devices').fill('192.0.2.10')
  await expect(tree.getByRole('row')).toHaveCount(2)
  await page.getByLabel('Filter devices').fill('')
  await expectAccessible(page, 'Switch dependency tree')
  await page.screenshot({ path: '../.e2e/screenshots/switches-tree.png', fullPage: true })
  await page.getByRole('tab', { name: 'Graph' }).click()
  await page.getByRole('link', { name: '← All switches' }).click()
  await expect(page).toHaveURL(/\/switches$/)

  await page.getByLabel('Switch', { exact: true }).selectOption('sw1')
  await expect(page).toHaveURL(/\/switches\?switch=sw1$/)

  // The name opens the details page with the ports.
  await overview.getByRole('link', { name: 'sw1', exact: true }).click()
  await expect(page).toHaveURL(/\/switches\/sw1$/)
  await expect(page.getByRole('heading', { name: 'sw1', level: 1 })).toBeVisible()
  await expect(page.getByRole('img', { name: unsaved })).toBeVisible()
  const ports = page.getByRole('table', { name: 'Ports' })
  await expect(ports.getByRole('row').filter({ hasText: 'core-sw' })).toContainText('uplink')
  await expectAccessible(page, 'Switch ports')
  await page.screenshot({ path: '../.e2e/screenshots/switches.png', fullPage: true })

  // Only port 1/1/5 may be changed.
  await expect(page.getByRole('button', { name: /^Change port/ })).toHaveCount(1)
  await page.getByRole('button', { name: 'Change port 1/1/5' }).click()
  const dialog = page.getByRole('dialog', { name: 'Port 1/1/5' })
  await dialog.getByLabel('Description').fill('esx1')
  await dialog.getByLabel('VLAN', { exact: true }).selectOption('20')
  await expectAccessible(page, 'Port dialog')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Port 1/1/5 was changed.')).toBeVisible()
  await expect(ports.getByRole('row').filter({ hasText: 'esx1' })).toContainText('20')
  // dcdash saved the configuration with the change.
  await expect(page.getByRole('img', { name: unsaved })).toHaveCount(0)

  // Projects of a port are the tags of its NetBox interface.
  await page.getByRole('button', { name: 'Change projects (port 1/1/2)' }).click()
  const projects = page.getByRole('dialog', { name: 'Projects of port 1/1/2' })
  await projects.getByLabel('Webshop').check()
  await projects.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('The projects of port 1/1/2 were saved.')).toBeVisible()
  await expect(ports.getByRole('row').filter({ hasText: 'app1' })).toContainText('Webshop')

  await page.getByRole('tab', { name: 'VLANs' }).click()
  await page.getByRole('button', { name: 'Create VLAN' }).click()
  const vlan = page.getByRole('dialog', { name: 'Create a VLAN' })
  await vlan.getByLabel('VLAN ID').fill('4001')
  await vlan.getByLabel('Name').fill('lab')
  await vlan.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('VLAN 4001 was saved.')).toBeVisible()
  const vlans = page.getByRole('table', { name: 'VLANs' })
  await expect(vlans.getByRole('row').filter({ hasText: 'lab' })).toBeVisible()
  await expectAccessible(page, 'Switch VLANs')
  await page.getByRole('button', { name: 'Delete VLAN 4001' }).click()
  await page
    .getByRole('dialog', { name: /Delete VLAN 4001/ })
    .getByRole('button', { name: 'Delete' })
    .click()
  await expect(page.getByText('VLAN 4001 was deleted.')).toBeVisible()

  // Backups (task 19.4): the running configuration is stored in git and downloaded, encrypted
  // to the key that zz-backup-keys.spec.ts added (task 22.2).
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Back up sw1 and download the backup' }).click()
  const file = await download
  expect(file.suggestedFilename()).toBe('sw1.cfg.asc')
  const text = await readFile((await file.path())!, 'utf8')
  expect(text).toMatch(/^-----BEGIN PGP MESSAGE-----/)
  expect(text).not.toContain('hostname')
  await expect(
    page.getByText('The configuration of sw1 was backed up and downloaded.'),
  ).toBeVisible()
  await page.getByRole('link', { name: '← All switches' }).click()
  await page.getByRole('button', { name: 'Back up all switches' }).click()
  await expect(page.getByText('1 of 1 backed up, 0 changed.')).toBeVisible()
})
