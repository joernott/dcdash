// SPDX-License-Identifier: GPL-3.0-or-later
// dcdash's own validation rules for forms (ADR 0012). The server checks the same rules
// (internal/workflow/form); both run the cases in its testdata/rules.json.

const macPattern = /^[0-9a-f]{2}([:-]?)[0-9a-f]{2}(\1[0-9a-f]{2}){4}$/i
const macDotted = /^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$/i

/** A MAC address: 00:11:22:aa:bb:cc, 00-11-..., 001122aabbcc or 0011.22aa.bbcc. */
export function isMac(value: string): boolean {
  return macPattern.test(value) || macDotted.test(value)
}

function ipv4Octets(s: string): boolean {
  const parts = s.split('.')
  return (
    parts.length === 4 && parts.every((p) => /^(0|[1-9][0-9]{0,2})$/.test(p) && Number(p) <= 255)
  )
}

function ipv6(s: string): boolean {
  if (!/^[0-9a-f:.]+$/i.test(s) || s.includes(':::')) return false
  const halves = s.split('::')
  if (halves.length > 2) return false
  const groups = (h: string) => (h === '' ? [] : h.split(':'))
  const parts = halves.flatMap(groups)
  let count = parts.length
  const last = parts[parts.length - 1]
  if (last !== undefined && last.includes('.')) {
    if (!ipv4Octets(last)) return false
    parts.pop()
    count += 1
  }
  if (!parts.every((p) => /^[0-9a-f]{1,4}$/i.test(p))) return false
  return halves.length === 2 ? count < 8 : count === 8
}

/** A network in CIDR notation: 192.0.2.0/24 or 2001:db8::/32. The address may have host bits. */
export function isCidr(value: string): boolean {
  const m = /^([^/]+)\/([0-9]{1,3})$/.exec(value)
  if (!m) return false
  const [, addr, bits] = m as unknown as [string, string, string]
  if (bits.length > 1 && bits.startsWith('0')) return false
  const n = Number(bits)
  if (ipv4Octets(addr)) return n <= 32
  return ipv6(addr) && n <= 128
}

/** A host name (RFC 1123): labels of letters, digits and hyphens, at most 253 characters. */
export function isHostname(value: string): boolean {
  const name = value.endsWith('.') ? value.slice(0, -1) : value
  if (name === '' || name.length > 253) return false
  return name.split('.').every((l) => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i.test(l))
}

export const customRules = { mac: isMac, cidr: isCidr, hostname: isHostname } as const
export type CustomRule = keyof typeof customRules
