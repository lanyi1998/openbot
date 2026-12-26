import { t } from './i18n'

const pending = new Set<string>()
let requested = false

export function requestReplyPermission() {
  if (requested || !window.isSecureContext || !window.Notification || Notification.permission !== 'default') return
  requested = true
  try {
    void Notification.requestPermission().catch(() => {})
  } catch {
    // Some browsers expose notifications but disallow requests in this context.
  }
}

export function trackReply(key: string) {
  if (window.Notification && Notification.permission !== 'denied') pending.add(key)
}

export function clearReplies() {
  pending.clear()
}

export function notifyReplies(
  prefix: string,
  runs: { id: string; status: string }[],
  name: string,
  contentFor: (runId: string) => string,
  open: () => void,
) {
  if (!pending.size) return
  for (const run of runs) {
    const key = prefix + run.id
    if (run.status === 'queued' || run.status === 'running' || !pending.delete(key)) continue
    if (run.status !== 'completed' || !document.hidden || Notification.permission !== 'granted') continue
    const content = Array.from(contentFor(run.id).trim().replace(/\s+/g, ' '))
    const body = content.slice(0, 160).join('') + (content.length > 160 ? '…' : '')
    try {
      const notification = new Notification(`${name} · ${t('回复已完成')}`, { body })
      notification.onclick = () => {
        notification.close()
        window.focus()
        open()
      }
    } catch {
      // Desktop notifications may be unavailable even with permission.
    }
  }
}
