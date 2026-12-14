// SPDX-License-Identifier: GPL-3.0-or-later
// Loads Vueform on demand (ADR 0012): only pages with forms load it, the rest of the
// interface stays small. Everything comes from the bundle, nothing from external URLs.

import type { App } from 'vue'

import { sharedRules, type CustomRule } from './rules'

/** The messages of dcdash's own rules per language (with Vueform's :attribute). */
export type RuleMessages = Record<'en' | 'de', Record<CustomRule, string>>

const installed = new WeakMap<App, Promise<void>>()

/** Installs Vueform in the app once; later calls wait for the first. */
export function installVueform(app: App, messages: RuleMessages): Promise<void> {
  let p = installed.get(app)
  if (!p) {
    p = install(app, messages)
    installed.set(app, p)
    p.catch(() => installed.delete(app))
  }
  return p
}

async function install(app: App, messages: RuleMessages) {
  const [{ default: Vueform, defineConfig, Validator }, { default: theme }, en, de] =
    await Promise.all([
      import('@vueform/vueform'),
      import('@vueform/vueform/dist/vueform'),
      import('@vueform/vueform/locales/en'),
      import('@vueform/vueform/locales/de'),
      import('@vueform/vueform/dist/vueform.css'),
      import('./theme.css'),
    ])

  const rules: Record<string, unknown> = {}
  for (const [name, check] of Object.entries(sharedRules)) {
    rules[name] = class extends Validator {
      check(value: unknown) {
        // A number input (forceNumbers) gives numbers; the rules check their text.
        if (typeof value === 'number') return Number.isFinite(value) && check(String(value))
        return typeof value === 'string' && check(value)
      }
    }
  }
  const locale = (
    base: { default?: Record<string, unknown> } & Record<string, unknown>,
    l: 'en' | 'de',
  ) => {
    const m = (base.default ?? base) as Record<string, unknown>
    return { ...m, validation: { ...(m.validation as object), ...messages[l] } }
  }

  app.use(
    Vueform,
    defineConfig({
      theme,
      locales: { en: locale(en, 'en'), de: locale(de, 'de') },
      locale: 'en',
      fallbackLocale: 'en',
      rules,
      env: 'production',
      floatPlaceholders: false,
    } as never),
  )
}
