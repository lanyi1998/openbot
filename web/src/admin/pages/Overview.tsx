import { t } from '../../lib/i18n'
import { useState } from 'react'
import { Activity, AlertTriangle, CheckCircle2, Clock3, Search, Users } from 'lucide-react'
import { adminApi } from '../api'
import { useAdminStore } from '../store'
import type { AdminRuntimeRun } from '../types'
import { Alert, CardHeader, EmptyState, LoadingState, MessageDialog, PageHeader, Pagination, Panel, formatClock, formatCount, formatDateTime, useAdminLoad } from '../ui'

const statCards = [
  { key: 'totalUsers' as const, title: t('总用户数'), description: t('全部注册账号'), icon: Users, tint: 'bg-[#e8eef7] text-[#41688f]' },
  { key: 'runningBots' as const, title: t('运行中的 Bot'), description: t('活跃的 Bot 运行容器'), icon: Activity, tint: 'bg-[#f4e9dc] text-[#8a5a36]' },
]

const statusOptions = [
  { value: 'failed', label: t('失败') },
  { value: 'all', label: t('全部') },
  { value: 'queued', label: t('排队中') },
  { value: 'running', label: t('运行中') },
  { value: 'completed', label: t('已完成') },
  { value: 'cancelled', label: t('已取消') },
]

function statusBadge(status: string) {
  const map: Record<string, { cls: string; label: string }> = {
    failed: { cls: 'bg-error/10 text-error', label: t('失败') },
    completed: { cls: 'bg-success/10 text-success', label: t('已完成') },
    running: { cls: 'bg-info/10 text-info', label: t('运行中') },
    queued: { cls: 'bg-warning/10 text-warning', label: t('排队中') },
    cancelled: { cls: 'bg-base-200 text-base-content/55', label: t('已取消') },
  }
  const item = map[status] ?? { cls: 'bg-base-200 text-base-content/55', label: status }
  return <span className={`inline-flex rounded-full px-2.5 py-1 text-xs font-medium ${item.cls}`}>{item.label}</span>
}

function RunRow({ run }: { run: AdminRuntimeRun }) {
  return (
    <tr className="align-top transition-colors hover:bg-base-200/30">
      <td className="whitespace-nowrap py-4 pl-6 pr-4">
        <div className="tabular-nums">{formatDateTime(run.createdAt)}</div>
        <div className="mt-1 break-all font-mono text-[11px] text-base-content/40">{run.id}</div>
        {run.finishedAt && <div className="mt-1 text-xs text-base-content/45">{t("结束")} {formatClock(run.finishedAt)}{run.duration ? ` · ${run.duration}` : ''}</div>}
      </td>
      <td className="whitespace-normal py-4 pr-4">
        <div className="font-medium">{run.botName || '—'}</div>
        <div className="mt-0.5 text-sm text-base-content/55">{t("用户")} {run.userId}</div>
        <div className="mt-0.5 break-all font-mono text-[11px] text-base-content/40">{run.botId}</div>
      </td>
      <td className="whitespace-nowrap px-4 py-4">{statusBadge(run.status)}</td>
      <td className="max-w-lg min-w-56 whitespace-normal py-4 pl-4 pr-6">
        {run.failureStage ? (
          <div className="space-y-1">
            <div className="font-medium text-error">{run.failureStage}</div>
            <div className="text-sm text-base-content/75">{run.failureDetail}</div>
            {run.error && <div className="text-xs text-base-content/45">{t("用户消息 —")} {run.error}</div>}
            {!run.claimed && <div className="text-xs text-warning">{t("未收到运行时回调")}</div>}
          </div>
        ) : <span className="text-base-content/30">—</span>}
      </td>
    </tr>
  )
}

export default function Overview() {
  const token = useAdminStore((state) => state.session!.token)
  const { data, loading, error } = useAdminLoad(() => adminApi.overview(token), [token])

  const [status, setStatus] = useState('failed')
  const [query, setQuery] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const runtime = useAdminLoad(() => adminApi.runtime(token, { page, status, q: search }), [token, page, status, search])
  const [clearing, setClearing] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'success' | 'error'; message: string } | null>(null)

  function submitSearch(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setPage(1)
    setSearch(query.trim())
  }

  async function clearLogs() {
    if (clearing) return
    const label = statusOptions.find((option) => option.value === status)?.label ?? status
    const scope = search ? t("状态「{0}」且关键词「{1}」", label, search) : t("状态「{0}」", label)
    if (!window.confirm(t("确认清除{0}下的运行记录？此操作不可恢复。", scope))) return
    setClearing(true)
    setNotice(null)
    try {
      const result = await adminApi.clearRuntime(token, { status, q: search })
      setNotice({ kind: 'success', message: t("已清除 {0} 条运行记录。", result.deleted) })
      if (page !== 1) setPage(1)
      else await runtime.reload()
    } catch (err) {
      setNotice({ kind: 'error', message: err instanceof Error ? err.message : t('清除运行记录失败') })
    } finally {
      setClearing(false)
    }
  }

  return (
    <>
      <PageHeader title={t("概览")} description={t("用户统计、运行时健康检查与执行诊断 · Asia/Shanghai")} />
      <Alert>{error}</Alert>
      {loading && !data ? <LoadingState /> : (
        <section className="mb-8 grid grid-cols-1 gap-4 sm:grid-cols-2" aria-label={t("用户统计")}>
          {statCards.map(({ key, title, description, icon: Icon, tint }) => (
            <Panel key={key} className="p-6">
              <div className="flex items-start justify-between gap-4">
                <div>
                  <div className="text-sm font-medium text-base-content/55">{title}</div>
                  <div className="mt-3 text-[34px] font-semibold leading-none tracking-tight tabular-nums">{formatCount(data?.[key])}</div>
                  <div className="mt-3 text-xs text-base-content/45">{description}</div>
                </div>
                <span className={`grid size-11 shrink-0 place-items-center rounded-2xl ${tint}`}>
                  <Icon size={20} strokeWidth={1.8} />
                </span>
              </div>
            </Panel>
          ))}
        </section>
      )}

      <Alert>{runtime.error}</Alert>
      {runtime.loading && !runtime.data ? <LoadingState /> : runtime.data && (
        <div className="grid gap-6">
          <section className="grid gap-4 md:grid-cols-3">
            {runtime.data.checks.map((check) => {
              const tone = check.ready ? 'bg-[#e6f0e9] text-[#3f7353]' : check.pending ? 'bg-[#f7ebd9] text-[#8a6427]' : 'bg-error/10 text-error'
              const Icon = check.ready ? CheckCircle2 : check.pending ? Clock3 : AlertTriangle
              return (
                <Panel key={check.name} className="p-5">
                  <div className="flex items-start gap-3.5">
                    <span className={`grid size-10 shrink-0 place-items-center rounded-xl ${tone}`}><Icon size={18} strokeWidth={1.8} /></span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-medium">{check.name}</span>
                        <span className={`rounded-full px-2.5 py-0.5 text-xs font-medium ${check.ready ? 'bg-success/10 text-success' : check.pending ? 'bg-warning/10 text-warning' : 'bg-error/10 text-error'}`}>
                          {check.ready ? t('就绪') : check.pending ? t('准备中') : t('需处理')}
                        </span>
                      </div>
                      <p className="mt-2 break-words text-sm leading-relaxed text-base-content/60">{check.detail}</p>
                    </div>
                  </div>
                </Panel>
              )
            })}
          </section>
          <Panel>
            <CardHeader title={t("执行历史")} description={t("按状态和关键词检索最近运行记录")} extra={<span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{runtime.data.total} {t("条记录")}</span>} />
            <form onSubmit={submitSearch} className="flex flex-wrap items-end gap-3 border-t border-base-300/70 px-6 py-5">
              <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-medium">
                {t("搜索运行")}<span className="relative block">
                  <Search size={15} className="pointer-events-none absolute left-3.5 top-1/2 -translate-y-1/2 text-base-content/35" />
                  <input value={query} onChange={(event) => setQuery(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 pl-9 shadow-none" placeholder={t("用户 ID、Bot 名称、Bot ID 或 Run ID")} maxLength={200} />
                </span>
              </label>
              <label className="flex flex-col gap-1.5 text-sm font-medium">
                {t("状态")}<select value={status} onChange={(event) => { setPage(1); setStatus(event.target.value) }} className="select h-10 w-36 rounded-xl border-base-300 shadow-none">
                  {statusOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
                </select>
              </label>
              <button type="submit" className="btn btn-primary h-10 rounded-xl px-5">{t("搜索")}</button>
              <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 text-error shadow-none hover:bg-error/10" disabled={clearing} onClick={() => void clearLogs()}>
                {clearing ? t('清除中…') : t('清除')}
              </button>
            </form>
            {!runtime.data.runs.length ? <EmptyState>{t("没有匹配的运行记录")}</EmptyState> : (
              <div className="overflow-x-auto border-t border-base-300/70">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="whitespace-nowrap border-b border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                      <th scope="col" className="py-3 pl-6 pr-4">{t("时间 / Run ID")}</th>
                      <th scope="col" className="py-3 pr-4">{t("用户 / Bot")}</th>
                      <th scope="col" className="px-4 py-3">{t("状态")}</th>
                      <th scope="col" className="py-3 pl-4 pr-6">{t("失败阶段 / 原因")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {runtime.data.runs.map((run) => <RunRow key={run.id} run={run} />)}
                  </tbody>
                </table>
              </div>
            )}
            <Pagination page={runtime.data.page} pages={runtime.data.pages} onChange={setPage} />
          </Panel>
        </div>
      )}
      {notice && <MessageDialog kind={notice.kind} message={notice.message} onClose={() => setNotice(null)} />}
    </>
  )
}
