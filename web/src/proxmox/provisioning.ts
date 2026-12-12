// SPDX-License-Identifier: GPL-3.0-or-later
// Creating and deleting guests: guests are created by the shipped workflow create-guest
// (task 26.2); deleting needs admin on the guest.

/** Permission to create or delete a guest. */
export function guestAdminPermission(cluster: string, type: string, vmid: number): string {
  return `proxmox:${cluster}:${type}/${vmid}:admin`
}
