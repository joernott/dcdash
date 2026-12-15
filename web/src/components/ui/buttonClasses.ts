// SPDX-License-Identifier: GPL-3.0-or-later
// The look of a button, shared by BaseButton and links that look like buttons.

export type ButtonVariant = 'primary' | 'secondary' | 'danger' | 'ghost'
export type ButtonSize = 'sm' | 'md'

const variants: Record<ButtonVariant, string> = {
  primary: 'bg-primary text-primary-fg hover:bg-primary-hover',
  secondary: 'border border-border bg-surface-raised text-fg hover:bg-surface-sunken',
  danger: 'bg-danger text-danger-fg hover:opacity-90',
  ghost: 'text-fg hover:bg-surface-sunken',
}
const sizes: Record<ButtonSize, string> = { sm: 'px-2.5 py-1 text-sm', md: 'px-4 py-2' }

/** The classes of a button of the variant and size. */
export function buttonClasses(variant: ButtonVariant, size: ButtonSize): string[] {
  return [
    'inline-flex items-center justify-center gap-2 rounded-md font-medium transition-colors',
    'disabled:cursor-not-allowed disabled:opacity-50',
    variants[variant],
    sizes[size],
  ]
}
