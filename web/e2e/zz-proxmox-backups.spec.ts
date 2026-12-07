// SPDX-License-Identifier: GPL-3.0-or-later
// Snapshots and backups of db (102) against the fake Proxmox API (test/pvefake, see
// server.sh): snapshot, rollback and deletion; a backup to the fake Proxmox Backup Server
// "pbs", browsing its files with single and archive downloads, restoring over the guest and
// deleting a backup. bob has admin on qemu/102. Runs after proxmox.spec.ts, which starts db.
import { readFile } from 'node:fs/promises'

import { expect, test, type Page } from '@playwright/test'

import { expectAccessible } from './a11y'

async function login(page: Page) {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()
}

test('snapshots and backups of a VM', async ({ page }) => {
  test.setTimeout(60_000)
  await login(page)
  await page.goto('/proxmox/lab/qemu/102')
  await expect(page.getByRole('heading', { name: 'db', level: 1 })).toBeVisible()
  const header = page.getByRole('group', { name: 'Actions for db' })

  // Restoring over the guest needs it stopped.
  if (await header.getByRole('button', { name: 'Stop' }).isVisible()) {
    await header.getByRole('button', { name: 'Stop' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Stop' }).click()
    await expect(page.getByText('Done: db (102): Stop')).toBeVisible()
  }

  // Snapshot from the header, then rollback and deletion in the tab.
  await header.getByRole('button', { name: 'Create snapshot' }).click()
  const snapDialog = page.getByRole('dialog', { name: 'Create snapshot' })
  await snapDialog.getByLabel('Name', { exact: true }).fill('before_e2e')
  await snapDialog.getByLabel('Description').fill('e2e test')
  await snapDialog.getByRole('button', { name: 'Create snapshot' }).click()
  await expect(page.getByText('Done: db (102): snapshot before_e2e')).toBeVisible()

  await page.getByRole('tab', { name: 'Snapshots' }).click()
  await expect(page).toHaveURL(/tab=snapshots/)
  const snaps = page.getByRole('table', { name: 'Snapshots' })
  const snap = snaps.getByRole('row', { name: /before_e2e/ })
  await expect(snap).toContainText('current state')
  await expect(snap).toContainText('e2e test')
  await expectAccessible(page, 'Proxmox snapshots')
  await snap.getByRole('button', { name: 'Roll back' }).click()
  await expect(page.getByRole('dialog', { name: 'Roll back' })).toContainText(
    'Roll db (102) back to the snapshot before_e2e?',
  )
  await page
    .getByRole('dialog', { name: 'Roll back' })
    .getByRole('button', { name: 'Roll back' })
    .click()
  await expect(page.getByText('Done: db (102): roll back to before_e2e')).toBeVisible()
  await snap.getByRole('button', { name: 'Delete snapshot' }).click()
  await page
    .getByRole('dialog', { name: 'Delete snapshot' })
    .getByRole('button', { name: 'Delete snapshot' })
    .click()
  await expect(page.getByText('Done: db (102): delete snapshot before_e2e')).toBeVisible()
  await expect(snaps).toContainText('No snapshots.')

  // Backups: the seeded ones, then a new one on pbs.
  await page.getByRole('tab', { name: 'Backups' }).click()
  const backups = page.getByRole('table', { name: 'Backups' })
  await expect(backups.getByRole('row')).toHaveCount(3) // header + pbs + protected local
  const local = backups.getByRole('row', { name: /protected/ })
  await expect(local.getByRole('button', { name: 'Delete backup' })).toBeDisabled()
  await expectAccessible(page, 'Proxmox backups')

  await header.getByRole('button', { name: 'Back up' }).click()
  const backupDialog = page.getByRole('dialog', { name: 'Back up' })
  await backupDialog.getByLabel('Storage').selectOption('pbs')
  await backupDialog.getByLabel('Notes').fill('{{guestname}} e2e')
  await backupDialog.getByRole('button', { name: 'Start backup' }).click()
  await expect(page.getByText('Done: db (102): backup to pbs')).toBeVisible()
  await expect(backups.getByRole('row')).toHaveCount(4)
  await expect(backups.getByRole('row', { name: /db e2e/ })).toBeVisible()

  // Browse the nightly backup on pbs and download a file and an archive.
  const nightly = backups.getByRole('row', { name: /db nightly/ })
  await nightly.getByRole('button').first().click()
  const browser = page.getByTestId('backup-browser')
  await browser.getByRole('button', { name: 'drive-scsi0.img.fidx' }).click()
  await expect(browser.getByRole('link', { name: 'README.txt' })).toBeVisible()
  await expectAccessible(page, 'Proxmox backup browser')
  await page.screenshot({ path: '../.e2e/screenshots/proxmox-backups.png', fullPage: true })

  const [file] = await Promise.all([
    page.waitForEvent('download'),
    browser.getByRole('link', { name: 'README.txt' }).click(),
  ])
  expect(file.suggestedFilename()).toBe('README.txt')
  expect(await readFile(await file.path(), 'utf8')).toBe('This is a backup of the fake.\n')

  await browser.getByLabel('Select etc').check()
  await browser.getByLabel('Select README.txt').check()
  await browser.getByLabel('Format').selectOption('zip')
  const [archive] = await Promise.all([
    page.waitForEvent('download'),
    browser.getByRole('button', { name: 'Download selection (2)' }).click(),
  ])
  expect(archive.suggestedFilename()).toBe('qemu-102-2026-12-01T02-00-00Z.zip')
  // A zip file starts with "PK".
  expect((await readFile(await archive.path())).subarray(0, 2).toString()).toBe('PK')

  // Restore over the guest after typing its name.
  await nightly.getByRole('button', { name: 'Restore' }).click()
  const restore = page.getByRole('dialog', { name: 'Restore' })
  await expect(restore.getByTestId('restore-warning')).toContainText('db (102)')
  await expect(restore.getByRole('button', { name: 'Restore' })).toBeDisabled()
  await restore.getByLabel('Type db to confirm').fill('db')
  await restore.getByRole('button', { name: 'Restore' }).click()
  await expect(page.getByText(/Done: db \(102\): restore backup of/)).toBeVisible()

  // Delete the new backup.
  await backups
    .getByRole('row', { name: /db e2e/ })
    .getByRole('button', { name: 'Delete backup' })
    .click()
  await page
    .getByRole('dialog', { name: 'Delete backup' })
    .getByRole('button', { name: 'Delete backup' })
    .click()
  await expect(page.getByText(/Done: db \(102\): delete backup of/)).toBeVisible()
  await expect(backups.getByRole('row')).toHaveCount(3)
})
