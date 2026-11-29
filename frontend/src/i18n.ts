import { Events } from '@wailsio/runtime'
import { readonly, ref } from 'vue'
import { LanguageChanged } from '../bindings/events'
import { GetLanguage, SetLanguage } from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'
import { messages, type MessageKey } from './messages'

export type Language = keyof typeof messages
const currentLanguage = ref<Language>('zh-CN')
export const language = readonly(currentLanguage)

export function isLanguage(value: unknown): value is Language {
  return value === 'zh-CN' || value === 'en'
}

function applyLanguage(value: Language) {
  currentLanguage.value = value
  document.documentElement.lang = value
}

// Each window has its own Vue state. Subscribe before reading the saved
// language so a concurrent change can't be lost during window startup.
export async function initLanguage() {
  let receivedUpdate = false
  Events.On(LanguageChanged, event => {
    if (!isLanguage(event.data)) return
    receivedUpdate = true
    applyLanguage(event.data)
  })
  try {
    const saved = await GetLanguage()
    if (!receivedUpdate && isLanguage(saved)) applyLanguage(saved)
  } catch {
    // The standalone frontend has no native service; keep the default.
  }
}

export async function changeLanguage(value: Language) {
  await SetLanguage(value)
  applyLanguage(value)
}

export function t(key: MessageKey, params?: Record<string, string | number>) {
  const message = messages[language.value][key]
  return params
    ? message.replace(/\{(\w+)\}/g, (token, name: string) => String(params[name] ?? token))
    : message
}
