import { intlLocale, t } from '../lib/i18n'
import { useEffect, useState } from 'react'
import { CheckCircle2, Copy, ExternalLink, Trash2, X } from 'lucide-react'
import { api } from '../lib/api'
import { copyText } from '../lib/format'
import { shareURL } from '../lib/share'
import type { ShareLink } from '../lib/types'
import { useChatStore } from '../store/chatStore'
import Login from './Login'
import SettingsShell from './SettingsShell'

function formatDate(timestamp: number) {
  if (!timestamp) return '—'
  return new Intl.DateTimeFormat(intlLocale(), { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }).format(timestamp)
}

export default function SharesPage() {
  const session = useChatStore((state) => state.session)
  const token = useChatStore((state) => state.session?.token)
  const login = useChatStore((state) => state.login)
  const [shares, setShares] = useState<ShareLink[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busyId, setBusyId] = useState<string | null>(null)

  useEffect(() => {
    if (!token) { setLoading(false); return }
    let active = true
    setLoading(true)
    api.shares(token).then((list) => { if (active) setShares(list) }).catch((err) => {
      if (active) setError(err instanceof Error ? err.message : t('无法加载分享链接'))
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 2600)
    return () => window.clearTimeout(timer)
  }, [notice])

  if (!session) return <Login onLogin={login} />

  async function copyShare(item: ShareLink) {
    try {
      await copyText(shareURL(item.token))
      setNotice(t('分享链接已复制'))
    } catch {
      setNotice(t('剪贴板不可用，请点击链接手动复制'))
    }
  }

  async function revokeShare(item: ShareLink) {
    if (!token || busyId) return
    if (!window.confirm(t("取消分享「{0}」？该链接将立即失效。", item.targetName))) return
    setBusyId(item.id)
    setError('')
    try {
      await api.deleteShare(token, item.id)
      setShares((list) => list.filter((share) => share.id !== item.id))
      setNotice(t('已取消分享'))
    } catch (err) {
      setError(err instanceof Error ? err.message : t('取消分享失败'))
    } finally {
      setBusyId(null)
    }
  }

  return (
    <SettingsShell title={t("分享链接")} description={t("已创建的只读分享链接，任何获得链接的人都可以实时查看消息记录")}>
      {error && <p className="mb-4 rounded-xl bg-error/10 px-3.5 py-2.5 text-sm text-error" role="alert">{error}</p>}
      <section className="overflow-hidden rounded-2xl border border-base-300/80 bg-base-100 shadow-[0_1px_2px_rgba(16,24,40,0.04)]">
        <div className="flex items-center justify-between px-6 py-5">
          <div>
            <h2 className="text-base font-semibold tracking-tight">{t("分享列表")}</h2>
            <p className="mt-1 text-sm text-base-content/55">{t("Bot 与群聊的只读分享")}</p>
          </div>
          <span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{shares.length} {t("个链接")}</span>
        </div>
        {loading ? (
          <div className="flex items-center justify-center gap-2 border-t border-base-300/70 py-16 text-sm text-base-content/50"><span className="loading loading-spinner loading-sm" />{t("加载中…")}</div>
        ) : !shares.length ? (
          <div className="border-t border-base-300/70 px-6 py-16 text-center text-sm text-base-content/50">{t("暂无分享链接")}</div>
        ) : (
          <div className="overflow-x-auto border-t border-base-300/70">
            <table className="w-full text-sm">
              <thead>
                <tr className="whitespace-nowrap border-b border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="py-3 pl-6 pr-4">{t("目标")}</th>
                  <th scope="col" className="px-4 py-3">{t("类型")}</th>
                  <th scope="col" className="px-4 py-3">{t("创建时间")}</th>
                  <th scope="col" className="px-4 py-3">{t("分享链接")}</th>
                  <th scope="col" className="py-3 pl-4 pr-6 text-right">{t("操作")}</th>
                </tr>
              </thead>
              <tbody>
                {shares.map((item) => {
                  const url = shareURL(item.token)
                  return (
                    <tr key={item.id} className="transition-colors hover:bg-base-200/30">
                      <td className="whitespace-nowrap py-4 pl-6 pr-4 font-medium">{item.targetName}</td>
                      <td className="whitespace-nowrap px-4 py-4">
                        <span className={`rounded-full px-2.5 py-1 text-xs font-medium ${item.targetType === 'group' ? 'bg-[#e8eef7] text-[#41688f]' : 'bg-[#f4e9dc] text-[#8a5a36]'}`}>{item.targetType === 'group' ? t('群聊') : 'Bot'}</span>
                      </td>
                      <td className="whitespace-nowrap px-4 py-4 tabular-nums text-base-content/65">{formatDate(item.createdAt)}</td>
                      <td className="max-w-[320px] px-4 py-4">
                        <a href={url} target="_blank" rel="noreferrer" className="flex items-center gap-1.5 text-primary hover:underline" title={url}>
                          <span className="truncate">{url}</span>
                          <ExternalLink size={13} className="shrink-0" />
                        </a>
                      </td>
                      <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                        <div className="flex items-center justify-end gap-1">
                          <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" onClick={() => void copyShare(item)} title={t("复制链接")} aria-label={t("复制 {0} 分享链接", item.targetName)}>
                            <Copy size={15} />
                          </button>
                          <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" disabled={busyId !== null} onClick={() => void revokeShare(item)} title={t("取消分享")} aria-label={t("取消 {0} 分享", item.targetName)}>
                            <Trash2 size={15} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
      {notice && <div role="status" className="fixed bottom-8 left-1/2 z-50 flex max-w-[90vw] -translate-x-1/2 items-center gap-2.5 rounded-xl border border-base-300 bg-base-100 p-3 text-sm shadow-lg"><CheckCircle2 size={18} className="shrink-0 text-primary" /><span>{notice}</span><button className="btn btn-ghost btn-xs btn-circle" onClick={() => setNotice('')} aria-label={t("关闭提示")}><X size={14} /></button></div>}
    </SettingsShell>
  )
}
