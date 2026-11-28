import { createI18n } from 'vue-i18n'
import { readLocale, writeLocale, type LocaleCode } from '@/auth/session'
import { en } from './en'
import { fr } from './fr'

export const i18n = createI18n({
  legacy: false,
  locale: 'en',
  fallbackLocale: 'en',
  messages: { en, fr },
})

export function applyLocale(locale: string, storage: Storage = browserStorageSafe()): LocaleCode {
  const next = writeLocale(storage, locale)
  i18n.global.locale.value = next
  if (typeof document !== 'undefined') {
    document.documentElement.lang = next
  }
  return next
}

export function bootLocale(storage: Storage, language: string): LocaleCode {
  return applyLocale(readLocale(storage, language), storage)
}

function browserStorageSafe(): Storage {
  if (typeof sessionStorage !== 'undefined') {
    return sessionStorage
  }
  return {
    length: 0,
    clear() {},
    getItem() { return null },
    key() { return null },
    removeItem() {},
    setItem() {},
  }
}
