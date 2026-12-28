import { t } from '../lib/i18n'
import { CalendarClock, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Dialog } from './Dialogs'
import { api } from '../lib/api'
import { formatNextRun, formatRoutineSchedule, splitRoutineCron } from '../lib/format'
import type { RoutineForm } from '../lib/types'
import { useChatStore } from '../store/chatStore'

interface RoutineView {
  id: string
  name: string
  prompt: string
  cron?: string
  intervalMinutes: number
  enabled: boolean
  nextRunAt: string
}

interface RoutineSectionProps {
  target: { type: 'bot' | 'group'; id: string }
  title?: string
  emptyTitle?: string
  emptyHint?: string
}

const deviceZone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const zones = new Set([deviceZone, 'UTC', ...(Intl.supportedValuesOf?.('timeZone') ?? ['Asia/Shanghai', 'Asia/Tokyo', 'Europe/London', 'America/New_York'])])
const emptyForm: RoutineForm = { name: '', prompt: '', cron: '', intervalMinutes: 1440, enabled: true }

export default function RoutineSection({ target, title = t('例行任务'), emptyTitle = t('暂无定时任务'), emptyHint = t('点击右上角“新建”添加定时任务') }: RoutineSectionProps) {
  const token = useChatStore((state) => state.session?.token)
  const [routines, setRoutines] = useState<RoutineView[]>([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [error, setError] = useState('')
  const [actionError, setActionError] = useState('')
  const [toggling, setToggling] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<string | null>(null)
  const [showForm, setShowForm] = useState(false)
  const [form, setForm] = useState<RoutineForm>(emptyForm)
  const [editingId, setEditingId] = useState('')
  const [zone, setZone] = useState(deviceZone)
  const [saving, setSaving] = useState(false)

  const loadRoutines = useCallback(() => {
    if (!token) return Promise.resolve([])
    return target.type === 'bot' ? api.routines(token, target.id) : api.groupRoutines(token, target.id)
  }, [token, target.type, target.id])

  const load = useCallback(async (silent = false) => {
    if (!token) return
    if (silent) setRefreshing(true)
    try {
      setRoutines(await loadRoutines())
      setError('')
    } catch (err) {
      if (!silent) setError(err instanceof Error ? err.message : t('无法加载定时任务'))
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [token, loadRoutines])

  useEffect(() => {
    void load()
    const timer = window.setInterval(() => void load(true), 15000)
    return () => window.clearInterval(timer)
  }, [load])

  async function toggleRoutine(routine: RoutineView, enabled: boolean) {
    if (!token || toggling) return
    setToggling(routine.id)
    setActionError('')
    setRoutines((list) => list.map((item) => item.id === routine.id ? { ...item, enabled } : item))
    try {
      const payload: RoutineForm = { name: routine.name, prompt: routine.prompt, cron: routine.cron ?? '', intervalMinutes: routine.intervalMinutes, enabled }
      const updated = target.type === 'bot'
        ? await api.saveRoutine(token, target.id, routine.id, payload)
        : await api.saveGroupRoutine(token, target.id, routine.id, payload)
      setRoutines((list) => list.map((item) => item.id === updated.id ? updated : item))
    } catch (err) {
      setRoutines((list) => list.map((item) => item.id === routine.id ? { ...item, enabled: routine.enabled } : item))
      setActionError(err instanceof Error ? err.message : t('无法更新定时任务'))
    } finally {
      setToggling(null)
    }
  }

  async function removeRoutine(routine: RoutineView) {
    if (!token || deleting) return
    if (!window.confirm(t("删除定时任务「{0}」？", routine.name))) return
    setDeleting(routine.id)
    setActionError('')
    try {
      if (target.type === 'bot') await api.deleteRoutine(token, target.id, routine.id)
      else await api.deleteGroupRoutine(token, target.id, routine.id)
      setRoutines((list) => list.filter((item) => item.id !== routine.id))
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t('无法删除定时任务'))
    } finally {
      setDeleting(null)
    }
  }

  function openForm(routine?: RoutineView) {
    const { expression, zone } = splitRoutineCron(routine?.cron ?? '')
    setEditingId(routine?.id ?? '')
    setZone(expression ? zone : deviceZone)
    setForm(routine ? { name: routine.name, prompt: routine.prompt, cron: expression, intervalMinutes: routine.intervalMinutes, enabled: routine.enabled } : emptyForm)
    setActionError('')
    setShowForm(true)
  }

  async function saveForm() {
    if (!token || saving) return
    const name = form.name.trim()
    const prompt = form.prompt.trim()
    const expression = form.cron.trim()
    const cron = expression ? `CRON_TZ=${zone} ${expression}` : ''
    const intervalMinutes = Number(form.intervalMinutes)
    if (!name || !prompt) { setActionError(t('请填写任务名称和提示词')); return }
    if (!cron && (!Number.isFinite(intervalMinutes) || intervalMinutes < 1)) { setActionError(t('请填写 Cron 表达式或大于 0 的间隔分钟数')); return }
    setSaving(true)
    setActionError('')
    try {
      const payload: RoutineForm = { name, prompt, cron, intervalMinutes: cron ? 0 : intervalMinutes, enabled: form.enabled }
      if (editingId) {
        const updated = target.type === 'bot'
          ? await api.saveRoutine(token, target.id, editingId, payload)
          : await api.saveGroupRoutine(token, target.id, editingId, payload)
        setRoutines((list) => list.map((item) => item.id === editingId ? updated : item))
      } else {
        const created = target.type === 'bot'
          ? await api.createRoutine(token, target.id, payload)
          : await api.createGroupRoutine(token, target.id, payload)
        setRoutines((list) => [...list, created])
      }
      setShowForm(false)
    } catch (err) {
      setActionError(err instanceof Error ? err.message : editingId ? t('无法更新定时任务') : t('无法创建定时任务'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div>
      <div className="mb-3 flex items-center justify-between">
        <h3 className="text-[13px] font-semibold text-base-content/65">{title}</h3>
        <div className="flex items-center gap-1">
          <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/50" onClick={() => void load(true)} disabled={refreshing} title={t("刷新定时任务")} aria-label={t("刷新定时任务")}><RefreshCw size={15} className={refreshing ? 'animate-spin' : ''} /></button>
          <button type="button" className="btn btn-primary btn-xs h-7 min-h-0 rounded-lg px-2" onClick={() => openForm()} aria-label={t("新建定时任务")}><Plus size={13} />{t('新建')}</button>
        </div>
      </div>
      {!showForm && actionError && <div className="mb-3 rounded-xl border border-error/30 bg-error/5 px-3 py-2 text-xs text-error" role="alert">{actionError}</div>}
      {showForm && <Dialog id={target.type + '-routine'} title={editingId ? t('编辑定时任务') : t('新建定时任务')} onClose={() => { setShowForm(false); setActionError('') }}>
        {actionError && <p role="alert" className="mb-3 text-xs text-error">{actionError}</p>}
        <label className="block text-xs font-medium text-base-content/65" htmlFor={`${target.type}-routine-name`}>{t("名称")}</label>
        <input id={`${target.type}-routine-name`} maxLength={100} className="input input-sm mt-1 w-full rounded-lg border-base-300 bg-white shadow-none" value={form.name} onChange={(event) => setForm((current) => ({ ...current, name: event.target.value }))} placeholder={t("例如：每日进度汇总")} />
        <label className="mt-2 block text-xs font-medium text-base-content/65" htmlFor={`${target.type}-routine-prompt`}>{t("提示词")}</label>
        <textarea id={`${target.type}-routine-prompt`} rows={3} maxLength={8000} className="textarea textarea-sm mt-1 w-full rounded-lg border-base-300 bg-white shadow-none resize-none" value={form.prompt} onChange={(event) => setForm((current) => ({ ...current, prompt: event.target.value }))} placeholder={t("到点后发送的任务内容")} />
        <div className="mt-2 grid grid-cols-2 gap-2">
          <div>
            <label className="block text-xs font-medium text-base-content/65" htmlFor={`${target.type}-routine-cron`}>{t("Cron 表达式")}</label>
            <input id={`${target.type}-routine-cron`} maxLength={120} className="input input-sm mt-1 w-full rounded-lg border-base-300 bg-white shadow-none font-mono text-xs" value={form.cron} onChange={(event) => {
              const value = event.target.value
              const parsed = splitRoutineCron(value)
              if (parsed.expression !== value.trim()) {
                setZone(parsed.zone)
                setForm({ ...form, cron: parsed.expression })
              } else {
                setForm({ ...form, cron: value })
              }
            }} placeholder={t("例如：0 8 * * *")} />
          </div>
          <div>
            <label className="block text-xs font-medium text-base-content/65" htmlFor={`${target.type}-routine-interval`}>{t("间隔分钟（Cron 留空时）")}</label>
            <input id={`${target.type}-routine-interval`} type="number" min={1} max={525600} className="input input-sm mt-1 w-full rounded-lg border-base-300 bg-white shadow-none" value={form.intervalMinutes || ''} onChange={(event) => setForm((current) => ({ ...current, intervalMinutes: Number(event.target.value) }))} placeholder="1440" />
          </div>
        </div>
        <label className="mt-3 block text-xs font-medium text-base-content/65" htmlFor={target.type + '-routine-zone'}>{t('执行时区')}</label>
        <select id={target.type + '-routine-zone'} className="select select-sm mt-1 w-full rounded-lg border-base-300" disabled={!form.cron.trim()} value={zone} onChange={(event) => setZone(event.target.value)}>
          {!zones.has(zone) && <option value={zone}>{zone}</option>}
          {Array.from(zones, (value) => <option key={value} value={value}>{value}</option>)}
        </select>
        {!form.cron.trim() && <p className="mt-1 text-xs text-base-content/55">{t('按间隔执行的任务不受时区影响')}</p>}
        <div className="mt-3 flex items-center justify-between">
          <label className="inline-flex items-center gap-2 text-xs text-base-content/65"><input type="checkbox" className="toggle toggle-sm toggle-primary" checked={form.enabled} onChange={(event) => setForm((current) => ({ ...current, enabled: event.target.checked }))} />{editingId ? t("启用") : t("创建后立即启用")}</label>
          <button type="button" className="btn btn-primary btn-xs rounded-lg" disabled={saving} onClick={() => void saveForm()}>{saving && <span className="loading loading-spinner loading-xs" />}{editingId ? t('保存修改') : t('保存任务')}</button>
        </div>
      </Dialog>}
      {loading ? <div className="flex items-center justify-center gap-2 py-10 text-sm text-base-content/50"><span className="loading loading-spinner loading-xs" />{t("加载中…")}</div>
        : error ? <div className="rounded-xl border border-error/30 bg-error/5 px-3 py-4 text-center text-sm text-error">
          <p>{error}</p>
          <button type="button" className="btn btn-ghost btn-xs mt-2" onClick={() => void load()}>{t("重试")}</button>
        </div>
        : routines.length === 0 ? <div className="rounded-2xl border border-dashed border-base-300 px-4 py-10 text-center">
          <CalendarClock size={26} strokeWidth={1.6} className="mx-auto mb-2 text-base-content/35" />
          <p className="text-sm font-medium text-base-content/65">{emptyTitle}</p>
          <p className="mt-1 text-xs leading-relaxed text-base-content/45">{emptyHint}</p>
        </div>
        : <ul className="space-y-2.5">
          {routines.map((routine) => <li key={routine.id} className="rounded-2xl border border-base-300 bg-white px-3.5 py-3 shadow-sm">
            <div className="flex items-center justify-between gap-2">
              <p className="min-w-0 flex-1 truncate text-[14px] font-semibold text-base-content/90">{routine.name}</p>
              <input type="checkbox" className="toggle toggle-sm toggle-primary shrink-0" checked={routine.enabled} disabled={!!toggling || !!deleting} onChange={(event) => void toggleRoutine(routine, event.target.checked)} aria-label={t("{0}定时任务 {1}", routine.enabled ? t('停用') : t('启用'), routine.name)} title={routine.enabled ? t('点击停用') : t('点击启用')} />
              <button type="button" className="btn btn-ghost btn-circle btn-xs text-base-content/55 hover:text-primary" disabled={!!toggling || !!deleting} onClick={() => openForm(routine)} title={t('编辑定时任务')} aria-label={t('编辑定时任务') + ' ' + routine.name}>
                <Pencil size={13} />
              </button>
              <button type="button" className="btn btn-ghost btn-circle btn-xs text-base-content/45 hover:text-error" disabled={!!deleting} onClick={() => void removeRoutine(routine)} title={t("删除定时任务")} aria-label={t("删除定时任务 {0}", routine.name)}>{deleting === routine.id ? <span className="loading loading-spinner loading-xs" /> : <Trash2 size={13} />}</button>
            </div>
            <p className="mt-1.5 flex items-start gap-1.5 text-[13px] leading-5 text-base-content/65"><CalendarClock size={14} strokeWidth={1.8} className="mt-0.5 shrink-0 text-base-content/45" /><span>{formatRoutineSchedule(routine)}</span></p>
            {routine.enabled && routine.nextRunAt && <p className="mt-1 text-xs text-base-content/45">{t("下次运行：")}{formatNextRun(routine.nextRunAt, routine.cron ? splitRoutineCron(routine.cron).zone : deviceZone)}{!routine.cron && ' · ' + deviceZone}</p>}
          </li>)}
        </ul>}
    </div>
  )
}
