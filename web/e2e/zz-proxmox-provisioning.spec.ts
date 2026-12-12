// SPDX-License-Identifier: GPL-3.0-or-later
// Creating and deleting a guest against the fake Proxmox API (test/pvefake, see server.sh):
// the shipped workflow create-guest (task 26.2) clones the template 9000 with cloud-init, adds
// a DHCP reservation and a DNS record and starts the VM, which is then stopped and deleted.
// bob may create and delete guests with IDs 5000-5999. Runs after proxmox.spec.ts, which
// counts the guests.
import { expect, test, type Page } from '@playwright/test'

import { expectAccessible } from './a11y'

/** The selection with the label; its accessible name starts with the chosen value. */
function select(page: Page, label: string) {
  return page.getByRole('combobox', { name: new RegExp(`(^| )${label}$`) })
}

async function choose(page: Page, label: string, option: string | RegExp) {
  await select(page, label).click()
  await page.getByRole('option', { name: option }).first().click()
}

test('create a VM from a template and delete it', async ({ page }) => {
  // The longest flow of the suite: creation, hardware changes, stop and deletion.
  test.setTimeout(90_000)
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()

  // The button of the workflow in the slot proxmox.cluster.toolbar starts it for the cluster.
  await page.goto('/proxmox/lab')
  await page.getByRole('link', { name: 'Create' }).click()
  await expect(page.getByRole('heading', { name: 'Start Create a guest' })).toBeVisible()
  await expect(page.getByLabel('Virtual machine from a template')).toBeChecked({ timeout: 15_000 })
  await expect(select(page, 'Cluster')).toHaveAccessibleName('lab Cluster')
  await choose(page, 'Node', 'pve1')
  await choose(page, 'Template', /9000/)
  await page.getByLabel('Name', { exact: true }).fill('e2e-app')
  await page.getByLabel('Disk (GiB)').fill('20')
  await choose(page, 'Storage', 'local-lvm')
  await choose(page, 'Bridge', 'vmbr0')
  await page.getByLabel('VLAN (optional)').fill('100')
  await choose(page, 'IPv4', 'Static')
  await page.getByLabel('IPv4 address with prefix length').first().fill('192.0.2.50/24')
  await page.getByRole('switch', { name: 'Second network device' }).click()
  await choose(page, 'Bridge of the second device', 'vmbr0')
  await page.getByLabel('VLAN of the second device (optional)').fill('150')
  await page.getByLabel('Public SSH keys').fill('ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIE2e e2e@test')
  // bob may add reservations in 192.0.2.0/24 of kea4 and records in the zones of cf.
  await page
    .getByRole('switch', { name: 'Reserve an address for the first network device' })
    .click()
  await choose(page, 'DHCP server', 'kea4')
  await choose(page, 'Subnet', /192\.0\.2\.0\/24/)
  await page.getByLabel('Reserved address').fill('192.0.2.50')
  await page.getByRole('switch', { name: /^Add a DNS record for the address/ }).click()
  await choose(page, 'DNS provider', 'cf')
  await choose(page, 'Zone', 'example.net')
  await expectAccessible(page, 'Create guest: form')
  await page.getByRole('button', { name: 'Start' }).click()

  await expect(page.getByRole('heading', { name: 'Create a guest', level: 1 })).toBeVisible()
  await expect(page.getByText('Completed', { exact: true }).first()).toBeVisible({
    timeout: 30_000,
  })
  for (const step of [
    'Create the guest',
    'Reserve the address',
    'Add the DNS record',
    'Start the guest',
  ])
    await expect(page.getByText(step, { exact: true }).first()).toBeVisible()
  await expectAccessible(page, 'Create guest: instance')
  await page.screenshot({ path: '../.e2e/screenshots/proxmox-create.png', fullPage: true })

  await page.goto('/proxmox/lab/qemu/5000')
  await expect(page.getByRole('heading', { name: 'e2e-app', level: 1 })).toBeVisible()
  await page.getByRole('tab', { name: 'Configuration' }).click()
  await expect(page.getByText('ip=192.0.2.50/24')).toBeVisible()
  await page.getByRole('tab', { name: 'Overview' }).click()
  // Hardware: a new disk is hot-plugged, a memory change stays pending while the VM runs.
  const hardware = page.getByRole('region', { name: 'Hardware' })
  await hardware.getByRole('button', { name: 'Add disk' }).click()
  const addDisk = page.getByRole('dialog', { name: 'Add disk' })
  await addDisk.getByLabel('Size (GiB)').fill('8')
  await expectAccessible(page, 'Add disk')
  await addDisk.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(page.getByText('e2e-app: Add disk done.')).toBeVisible()
  const nics = page.getByRole('table', { name: 'Network devices' })
  await expect(nics.getByRole('row', { name: /net1/ })).toContainText('VLAN 150')
  const disks = page.getByRole('table', { name: 'Disks' })
  await expect(disks.getByRole('row', { name: /scsi1/ })).toContainText('8G')
  // Options are in their own tab.
  await page.getByRole('tab', { name: 'Options' }).click()
  await page
    .getByRole('region', { name: 'Options' })
    .getByRole('button', { name: 'Edit options' })
    .click()
  const options = page.getByRole('dialog', { name: 'Edit options' })
  await options.getByLabel('Memory (MiB)', { exact: true }).fill('4096')
  await options.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByTestId('pending-hint')).toBeVisible()
  await expectAccessible(page, 'Hardware')
  await page.screenshot({ path: '../.e2e/screenshots/proxmox-hardware.png', fullPage: true })

  // A running guest can't be deleted.
  await expect(page.getByRole('button', { name: 'Delete', exact: true }).first()).toBeDisabled()
  await page.getByRole('button', { name: 'Stop' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByText('Done: e2e-app (5000): Stop')).toBeVisible()

  await page.getByRole('button', { name: 'Delete', exact: true }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Delete guest' })
  await expect(dialog.getByRole('button', { name: 'Delete' })).toBeDisabled()
  await dialog.getByLabel('Type e2e-app to confirm').fill('e2e-app')
  await expectAccessible(page, 'Delete guest')
  await dialog.getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByText('e2e-app was deleted.')).toBeVisible()
  await expect(page).toHaveURL(/\/proxmox\/lab$/)
  const guests = page.getByRole('table', { name: 'Virtual machines and containers' })
  await expect(guests.getByRole('row')).toHaveCount(5)
})
