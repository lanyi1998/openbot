import { currentLocale, intlLocale, listSeparator, t } from './i18n'
import type { Message, Routine } from './types'
import { splitRoutineContent } from './routineMessage'

export function formatTime(timestamp: number) {
  return new Intl.DateTimeFormat(intlLocale(), { hour: '2-digit', minute: '2-digit', hour12: false }).format(timestamp)
}

export function formatDate(timestamp: number) {
  const date = new Date(timestamp)
  const today = new Date()
  const yesterday = new Date(today)
  yesterday.setDate(today.getDate() - 1)
  if (date.toDateString() === today.toDateString()) return t('今天')
  if (date.toDateString() === yesterday.toDateString()) return t('昨天')
  return new Intl.DateTimeFormat(intlLocale(), { month: 'long', day: 'numeric' }).format(timestamp)
}

export function messagePreview(message?: Pick<Message, 'type' | 'content' | 'attachments'>) {
  if (!message) return t('开始一段新对话')
  if (message.type === 'routine') return [t('定时任务'), splitRoutineContent(message.content).name].join(' ').trim()
  return message.content.replace(/[*`#]/g, '').replace(/\s+/g, ' ').trim() || message.attachments?.map(({ name }) => name).join(listSeparator()) || t('新消息')
}

export async function copyText(text: string) {
  if (!navigator.clipboard) throw new Error('Clipboard unavailable')
  await navigator.clipboard.writeText(text)
}

export function formatFileSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export function splitRoutineCron(cron: string) {
  const value = cron.trim()
  const match = value.match(/^(?:CRON_TZ|TZ)=(\S+)\s+/)
  return { expression: match ? value.slice(match[0].length) : value, zone: match?.[1] ?? 'UTC' }
}

export function formatRoutineSchedule(routine: Pick<Routine, 'cron' | 'intervalMinutes'>) {
  if (!routine.cron?.trim()) {
    const minutes = routine.intervalMinutes
    if (!minutes) return t('未设置时间')
    if (minutes % 1440 === 0) return t("每 {0} 天", minutes / 1440)
    if (minutes % 60 === 0) return t("每 {0} 小时", minutes / 60)
    return t("每 {0} 分钟", minutes)
  }
  const { expression, zone } = splitRoutineCron(routine.cron)
  const suffix = zone ? (currentLocale() === 'zh' ? `（${zone}）` : ` (${zone})`) : ''
  const parts = expression.split(/\s+/)
  if (parts.length !== 5) return expression + suffix
  const [minute, hour, day, month, weekday] = parts
  const everyDay = day === '*' && month === '*' && weekday === '*'
  const pad = (value: string) => value.padStart(2, '0')
  if (everyDay && /^\d+$/.test(minute) && /^\d+$/.test(hour)) return t("每天 {0}:{1}{2}", pad(hour), pad(minute), suffix)
  if (everyDay && /^\d+$/.test(minute) && /^\d+(,\d+)+$/.test(hour)) {
    const times = hour.split(',').map((value) => `${pad(value)}:${pad(minute)}`)
    return t("每天 {0} 和 {1}{2}", times.slice(0, -1).join(listSeparator()), times[times.length - 1], suffix)
  }
  if (everyDay && /^\*\/\d+$/.test(minute) && hour === '*') return t("每 {0} 分钟{1}", minute.slice(2), suffix)
  if (everyDay && /^\*\/\d+$/.test(hour) && minute === '*') return t("每 {0} 小时{1}", hour.slice(2), suffix)
  if (everyDay && /^\d+$/.test(minute) && /^\*\/\d+$/.test(hour)) return t("每 {0} 小时（第 {1} 分）{2}", hour.slice(2), minute, suffix)
  if (minute === '*' && hour === '*' && everyDay) return t("每分钟{0}", suffix)
  return expression + suffix
}

export function formatNextRun(value?: string, timeZone?: string) {
  if (!value) return ''
  const timestamp = Date.parse(value)
  if (Number.isNaN(timestamp)) return ''
  return new Intl.DateTimeFormat(intlLocale(), { timeZone, month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }).format(timestamp)
}
