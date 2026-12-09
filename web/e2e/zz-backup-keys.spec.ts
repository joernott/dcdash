// SPDX-License-Identifier: GPL-3.0-or-later
// The keyring of the backups (task 22.2): the switch backups are encrypted to the key of
// fixtures/backup-key.asc (see server.sh), which isn't in the keyring at first. bob may change
// the keyring (role backup-keys). Runs before zz-switches.spec.ts, which downloads the
// encrypted backup.
import { fileURLToPath } from 'node:url'

import { expect, test } from '@playwright/test'

import { expectAccessible } from './a11y'

const keyFile = fileURLToPath(new URL('./fixtures/backup-key.asc', import.meta.url))

test('backup keys: a missing recipient, upload, a key in use', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('User name').fill('bob')
  await page.getByLabel(/^Password$/).fill('bob-test-only')
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: /Welcome/ })).toBeVisible()

  await page.getByRole('link', { name: 'Backup keys' }).click()
  await expect(page).toHaveURL(/\/admin\/backup-keys$/)
  await expect(page.getByRole('heading', { name: 'Backup keys', level: 1 })).toBeVisible()
  const problems = page.getByRole('status', { name: "Backups that can't be encrypted" })
  await expect(problems).toContainText(
    'The switch backups are encrypted to 6FAC EDAB 7A78 1E62 8450  B235 A346 51BA FBBE BB44, but that key is not in the keyring.',
  )
  await expect(page.getByText('The keyring is empty.')).toBeVisible()
  await expect(page.getByText('The keyserver search is off')).toBeVisible()
  await expectAccessible(page, 'Backup keys, empty')

  await page.getByLabel('Key file').setInputFiles(keyFile)
  await page.getByRole('button', { name: 'Upload' }).click()
  await expect(
    page.getByText(
      'The key of dcdash e2e backups (test only) <backups@e2e.dcdash.test> was added.',
    ),
  ).toBeVisible()
  const row = page.getByRole('row').filter({ hasText: 'backups@e2e.dcdash.test' })
  await expect(row).toContainText('6FAC EDAB 7A78 1E62 8450  B235 A346 51BA FBBE BB44')
  await expect(row).toContainText('valid')
  await expect(row).toContainText('switch backups')
  await expect(problems).toHaveCount(0)
  // The switch backups are encrypted to it: it can't be deleted.
  await expect(row.getByRole('button', { name: /^Delete the key of/ })).toBeDisabled()
  await expectAccessible(page, 'Backup keys')
  await page.screenshot({ path: '../.e2e/screenshots/backup-keys.png', fullPage: true })
})
