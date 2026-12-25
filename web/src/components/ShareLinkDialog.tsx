import { t } from '../lib/i18n'
import { Check, Copy, Link2, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { copyText } from '../lib/format'
import { shareURL } from '../lib/share'
import type { ShareLink } from '../lib/types'
import { useChatStore } from '../store/chatStore'
import { Dialog } from './Dialogs'

export default function ShareLinkDialog({ targetType, targetId, onClose, onNotify }: {
  targetType: 'bot' | 'group'
  targetId: string
  onClose: () => void
  onNotify: (message: string) => void
}) {
  const token = useChatStore((state) => state.session?.token)
  const [share, setShare] = useState<ShareLink | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)
  const [revoking, setRevoking] = useState(false)
  const url = share ? shareURL(share.token) : ''

  useEffect(() => {
    if (!token || !targetId) { setLoading(false); setError(t('无法创建分享链接')); return }
    let active = true
    api.createShare(token, targetType, targetId).then((created) => {
      if (active) setShare(created)
    }).catch((err) => {
      if (active) setError(err instanceof Error ? err.message : t('无法创建分享链接'))
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token, targetType, targetId])

  async function copy() {
    if (!url) return
    try {
      await copyText(url)
      setCopied(true)
      onNotify(t('分享链接已复制'))
    } catch {
      onNotify(t('剪贴板不可用，可以在上方手动复制链接'))
    }
  }

  async function revoke() {
    if (!token || !share || revoking) return
    if (!window.confirm(t('取消分享后，该链接将立即失效，确定继续？'))) return
    setRevoking(true)
    try {
      await api.deleteShare(token, share.id)
      onNotify(t('已取消分享'))
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('取消分享失败'))
    } finally {
      setRevoking(false)
    }
  }

  return (
    <Dialog id="share-link" title={t("分享链接")} onClose={onClose}>
      {loading ? <div className="flex items-center justify-center gap-2 py-8 text-sm text-base-content/55"><span className="loading loading-spinner loading-sm" />{t("正在生成链接…")}</div>
        : share ? <div>
          <div className="mb-3 flex items-center gap-2 text-sm text-base-content/65"><Link2 size={16} /><span className="truncate font-medium text-base-content">{share.targetType === 'group' ? t('群聊') : 'Bot'} · {share.targetName}</span></div>
          <input readOnly className="input w-full rounded-xl border-base-300 bg-base-200 text-xs shadow-none" value={url} aria-label={t("分享链接")} onFocus={(event) => event.currentTarget.select()} />
          <p className="mt-2 text-xs leading-5 text-base-content/50">{t("任何获得该链接的人都可以实时查看消息记录，但不能发送消息或修改内容。")}</p>
          <div className="mt-4 flex gap-2">
            <button type="button" className="btn btn-primary flex-1 rounded-xl" onClick={() => void copy()}>{copied ? <Check size={17} /> : <Copy size={17} />}{copied ? t('已复制') : t('复制链接')}</button>
            <button type="button" className="btn btn-outline rounded-xl text-error" disabled={revoking} onClick={() => void revoke()} title={t("取消分享")} aria-label={t("取消分享")}>{revoking ? <span className="loading loading-spinner loading-xs" /> : <Trash2 size={17} />}</button>
          </div>
        </div> : <div className="py-6 text-center text-sm text-error">{error || t('无法创建分享链接')}</div>}
      {error && share && <p className="mt-3 text-xs text-error" role="alert">{error}</p>}
    </Dialog>
  )
}
