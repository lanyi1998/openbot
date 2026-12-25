export interface LocalePack {
  label: string
  messages: Record<string, string>
}

const STORAGE_KEY = 'openbot-locale'

// 每个 locales/*.ts 文件会自动注册为一种语言；新增语言只需添加对应文件。
const modules = import.meta.glob('./locales/*.ts', { eager: true, import: 'default' }) as Record<string, LocalePack>

const locales: Record<string, LocalePack> = {}
for (const [file, pack] of Object.entries(modules)) {
  const code = file.split('/').pop()!.replace(/\.ts$/, '')
  locales[code] = pack
}

function detectLocale(): string {
  if (typeof window !== 'undefined') {
    const saved = window.localStorage.getItem(STORAGE_KEY)
    if (saved && locales[saved]) return saved
  }
  const browser = typeof navigator !== 'undefined' ? navigator.language.toLowerCase() : 'zh'
  if (locales[browser]) return browser
  const matched = Object.keys(locales).find((code) => browser.startsWith(`${code}-`))
  return matched ?? 'zh'
}

let current = detectLocale()

export function currentLocale() {
  return current
}

export function listSeparator() {
  return currentLocale() === 'zh' ? '、' : ', '
}

export function intlLocale() {
  return currentLocale() === 'zh' ? 'zh-CN' : currentLocale()
}

export function availableLocales() {
  return Object.keys(locales).map((code) => ({ code, label: locales[code].label }))
}

export function setLocale(code: string) {
  if (code === current || !locales[code]) return
  window.localStorage.setItem(STORAGE_KEY, code)
  document.documentElement.lang = code
  window.location.reload()
}

export function t(source: string, ...args: unknown[]) {
  const template = locales[current]?.messages[source] ?? locales.zh?.messages[source] ?? source
  return template.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)] ?? ''))
}

export function translateServerMessage(message: string) {
  const messages = locales[current]?.messages
  if (!messages || !message) return message
  const exact = messages[message]
  if (exact !== undefined) return exact
  for (const [source, translated] of Object.entries(messages)) {
    if (source.endsWith('：') && message.startsWith(source)) return translated + message.slice(source.length)
  }
  return message
}

if (typeof document !== 'undefined') {
  document.documentElement.lang = current
}
