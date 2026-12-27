import { intlLocale, t } from '../lib/i18n'
import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { AlertTriangle, CheckCircle2, ChevronLeft, ChevronRight } from 'lucide-react'

export function useAdminLoad<T>(load: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const run = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      setData(await load())
    } catch (err) {
      setError(err instanceof Error ? err.message : t('加载失败，请稍后重试'))
    } finally {
      setLoading(false)
    }
  }, deps)
  useEffect(() => { void run() }, [run])
  return { data, loading, error, setError, reload: run }
}

export function PageHeader({ title, description, actions }: { title: string; description?: string; actions?: ReactNode }) {
  return (
    <header className="mb-8 flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 className="text-[26px] font-semibold leading-tight tracking-tight">{title}</h1>
        {description && <p className="mt-1.5 text-sm text-base-content/55">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </header>
  )
}

export function Alert({ kind = 'error', children }: { kind?: 'error' | 'success' | 'warning' | 'info'; children: ReactNode }) {
  if (!children) return null
  return <div className={`alert alert-${kind} mb-4 rounded-xl px-4 py-3 text-sm`} role={kind === 'error' ? 'alert' : 'status'}>{children}</div>
}

export function Panel({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <section className={`overflow-hidden rounded-2xl border border-base-300/80 bg-base-100 shadow-[0_1px_2px_rgba(16,24,40,0.04)] ${className}`}>
      {children}
    </section>
  )
}

export function CardHeader({ title, description, extra }: { title: string; description?: string; extra?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-5">
      <div>
        <h2 className="text-base font-semibold tracking-tight">{title}</h2>
        {description && <p className="mt-1 text-sm text-base-content/55">{description}</p>}
      </div>
      {extra}
    </div>
  )
}

export function Pagination({ page, pages, onChange }: { page: number; pages: number; onChange: (page: number) => void }) {
  if (pages <= 1) return null
  return (
    <nav className="flex flex-wrap items-center justify-between gap-3 border-t border-base-300/70 px-6 py-4" aria-label={t("分页")}>
      <span className="text-sm text-base-content/55">{t("第")} <span className="font-medium text-base-content">{page}</span> / {pages} {t("页")}</span>
      <div className="join">
        <button type="button" className="btn btn-sm join-item rounded-l-xl border-base-300 bg-base-100 shadow-none hover:bg-base-200" disabled={page <= 1} onClick={() => onChange(page - 1)}>
          <ChevronLeft size={15} />{t("上一页")}</button>
        <button type="button" className="btn btn-sm join-item rounded-r-xl border-base-300 bg-base-100 shadow-none hover:bg-base-200" disabled={page >= pages} onClick={() => onChange(page + 1)}>
          {t("下一页")}<ChevronRight size={15} />
        </button>
      </div>
    </nav>
  )
}

export function LoadingState({ label = t('加载中…') }: { label?: string }) {
  return <div className="flex items-center justify-center gap-2.5 py-20 text-sm text-base-content/50"><span className="loading loading-spinner loading-sm" />{label}</div>
}

export function EmptyState({ children, icon }: { children: ReactNode; icon?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 px-6 py-16 text-center text-sm text-base-content/50">
      {icon}
      <span>{children}</span>
    </div>
  )
}

const avatarPalette = [
  'bg-[#efe4d9] text-[#8a5a36]',
  'bg-[#e3ecf7] text-[#3f6188]',
  'bg-[#e4f0e8] text-[#3f7353]',
  'bg-[#f2e6f3] text-[#7a4b7e]',
  'bg-[#f7ebd9] text-[#8a6427]',
  'bg-[#e8e8f5] text-[#55558f]',
]

export function UserAvatar({ name, id, size = 'md' }: { name?: string; id: number; size?: 'md' | 'lg' }) {
  const label = (name || '?').trim().replace(/\s+/g, '').slice(0, 2).toUpperCase() || '?'
  const sizeClass = size === 'lg' ? 'size-12 text-base' : 'size-9 text-xs'
  return <span className={`grid shrink-0 place-items-center rounded-full font-semibold ${sizeClass} ${avatarPalette[id % avatarPalette.length]}`}>{label}</span>
}

export function StatusPill({ active, activeLabel = t('正常'), inactiveLabel = t('已删除') }: { active: boolean; activeLabel?: string; inactiveLabel?: string }) {
  return (
    <span className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium ${active ? 'bg-success/10 text-success' : 'bg-error/10 text-error'}`}>
      <span className={`size-1.5 rounded-full ${active ? 'bg-success' : 'bg-error'}`} />
      {active ? activeLabel : inactiveLabel}
    </span>
  )
}

// Row-level switch. It stops the click from toggling an enclosing <details>.
export function Switch({ active, disabled, label, onToggle }: { active: boolean; disabled?: boolean; label: string; onToggle: () => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={active}
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={(event) => { event.preventDefault(); event.stopPropagation(); onToggle() }}
      className={`relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors disabled:cursor-default ${active ? 'bg-primary' : 'bg-base-300'}`}
    >
      <span className={`size-4 rounded-full bg-white shadow-sm transition-transform ${active ? 'translate-x-[18px]' : 'translate-x-0.5'}`} />
    </button>
  )
}

// Labeled switch row used inside dialogs and forms.
export function SwitchField({ title, description, active, disabled, onToggle }: { title: string; description: string; active: boolean; disabled?: boolean; onToggle: () => void }) {
  return (
    <div className="flex items-center justify-between gap-4 rounded-xl border border-base-300/70 bg-base-200/20 px-4 py-3.5 text-sm">
      <span>
        <span className="block font-medium">{title}</span>
        <span className="mt-0.5 block text-xs text-base-content/45">{description}</span>
      </span>
      <Switch active={active} disabled={disabled} label={title} onToggle={onToggle} />
    </div>
  )
}

export function formatCount(value: number | null | undefined) {
  return value == null ? '—' : value.toLocaleString(intlLocale())
}

export function formatTokens(value: number | null | undefined) {
  if (!value) return '0'
  if (value >= 1e9) return `${(value / 1e9).toFixed(2)}B`
  if (value >= 1e6) return `${(value / 1e6).toFixed(2)}M`
  if (value >= 1e3) return `${(value / 1e3).toFixed(1)}K`
  return String(value)
}

export function formatDateTime(value?: string) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(intlLocale(), { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }).format(date)
}

export function formatClock(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return new Intl.DateTimeFormat(intlLocale(), { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }).format(date)
}

export function MessageDialog({ kind = 'success', title, message, onClose }: { kind?: 'success' | 'error'; title?: string; message: string; onClose: () => void }) {
  const Icon = kind === 'success' ? CheckCircle2 : AlertTriangle
  return (
    <div className="fixed inset-0 z-[60] grid place-items-center bg-black/30 p-4 backdrop-blur-[2px]" role="dialog" aria-modal="true">
      <section className="w-full max-w-md rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start gap-3.5 px-6 py-6">
          <span className={`grid size-10 shrink-0 place-items-center rounded-xl ${kind === 'success' ? 'bg-success/10 text-success' : 'bg-error/10 text-error'}`}><Icon size={19} strokeWidth={1.9} /></span>
          <div className="min-w-0 flex-1">
            <h2 className="text-base font-semibold">{title ?? (kind === 'success' ? t('操作成功') : t('操作失败'))}</h2>
            <p className="mt-2 break-words text-sm leading-relaxed text-base-content/65">{message}</p>
          </div>
        </div>
        <div className="flex justify-end border-t border-base-300/70 px-6 py-4">
          <button type="button" className="btn btn-primary h-9 rounded-xl px-5" onClick={onClose}>{t("知道了")}</button>
        </div>
      </section>
    </div>
  )
}
