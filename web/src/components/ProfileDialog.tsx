import { t } from '../lib/i18n'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronRight, LogOut, Trash2 } from 'lucide-react'
import { useChatStore } from '../store/chatStore'
import type { LLMInput } from '../lib/types'
import { Dialog } from './Dialogs'

export default function ProfileDialog({ onClose, onNotify }: { onClose: () => void; onNotify: (message: string) => void }) {
  const session = useChatStore((state) => state.session)
  const profile = useChatStore((state) => state.profile)
  const updateProfile = useChatStore((state) => state.updateProfile)
  const clearWorkspace = useChatStore((state) => state.clearWorkspace)
  const logout = useChatStore((state) => state.logout)
  const [name, setName] = useState(profile?.name || session?.login || '')
  const [busy, setBusy] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [error, setError] = useState('')
  const [confirmClearOpen, setConfirmClearOpen] = useState(false)
  const [confirmClearText, setConfirmClearText] = useState('')

  function llmInputs(): LLMInput[] {
    return (profile?.llms ?? []).map((item) => ({ id: item.id, name: item.name, apiFormat: item.apiFormat, baseUrl: item.baseUrl, model: item.model, apiKey: '' }))
  }

  async function saveName() {
    if (busy) return
    const trimmed = name.trim()
    if (!trimmed) { setName(profile?.name || session?.login || ''); return }
    if (trimmed === profile?.name) return
    setBusy(true)
    setError('')
    try {
      const saved = await updateProfile(trimmed, llmInputs())
      setName(saved.name)
      onNotify(t('名称已保存'))
    } catch (err) {
      setError(err instanceof Error ? err.message : t('保存失败，请重试'))
    } finally {
      setBusy(false)
    }
  }

  function clearAllData() {
    if (clearing || busy) return
    setConfirmClearText('')
    setError('')
    setConfirmClearOpen(true)
  }

  async function confirmClearAll() {
    if (clearing || confirmClearText.trim() !== t('清空数据')) return
    setClearing(true)
    setError('')
    try {
      await clearWorkspace()
      setConfirmClearOpen(false)
      setConfirmClearText('')
      onNotify(t('已清空全部 Bot 和群聊数据'))
    } catch (err) {
      setError(err instanceof Error ? err.message : t('清空数据失败，请重试'))
    } finally {
      setClearing(false)
    }
  }

  return (
    <>
      <Dialog id="profile-settings" title={t("个人设置")} onClose={onClose}>
        <div>
          <label className="block mb-1.5 text-sm font-medium" htmlFor="profile-name">{t("名称")}</label>
          <input id="profile-name" autoFocus required maxLength={50} className="input w-full rounded-xl border-base-300 shadow-none" value={name} placeholder={t("显示名称")} disabled={busy} onChange={(event) => setName(event.target.value)} onBlur={() => void saveName()} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); event.currentTarget.blur() } }} />
          <div className="mt-5 grid gap-2">
            <Link to="/llms" onClick={onClose} className="flex items-center justify-between rounded-xl border border-base-300 bg-base-200/30 px-3.5 py-3 text-sm font-medium transition-colors hover:bg-base-200">
              {t("自定义 LLM")}<ChevronRight size={16} className="text-base-content/40" />
            </Link>
            <Link to="/shares" onClick={onClose} className="flex items-center justify-between rounded-xl border border-base-300 bg-base-200/30 px-3.5 py-3 text-sm font-medium transition-colors hover:bg-base-200">
              {t("分享链接")}<ChevronRight size={16} className="text-base-content/40" />
            </Link>
          </div>
          {error && <p role="alert" className="mt-4 text-sm text-error">{error}</p>}
          <div className="mt-6 flex flex-col gap-2">
            <button type="button" className="btn btn-outline btn-error rounded-xl w-full justify-start" disabled={busy || clearing} onClick={clearAllData}>{clearing ? <span className="loading loading-spinner loading-xs" /> : <Trash2 size={17} />}{t("清空数据")}</button>
            <button type="button" className="btn btn-outline rounded-xl w-full justify-start" disabled={busy || clearing} onClick={() => { logout(); onClose() }}><LogOut size={17} />{t("退出登录")}</button>
          </div>
        </div>
      </Dialog>
      {confirmClearOpen && <Dialog id="profile-clear-confirm" title={t("确认清空数据")} onClose={() => { if (!clearing) { setConfirmClearOpen(false); setConfirmClearText(''); setError('') } }}>
        <div>
          <p className="text-sm leading-6 text-base-content/70">{t("此操作将永久删除全部 Bot、群聊、消息和文件，且无法恢复。")}</p>
          <label className="mt-4 block text-sm font-medium" htmlFor="profile-clear-confirm-input">{t("二次确认：请手动输入“清空数据”")}</label>
          <input id="profile-clear-confirm-input" autoFocus className="input mt-2 w-full rounded-xl border-base-300 shadow-none" value={confirmClearText} disabled={clearing} placeholder={t("清空数据")} autoComplete="off" onChange={(event) => { setConfirmClearText(event.target.value); setError('') }} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); void confirmClearAll() } }} />
          {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
          <div className="mt-5 flex justify-end gap-2">
            <button type="button" className="btn btn-ghost btn-sm rounded-lg" disabled={clearing} onClick={() => { setConfirmClearOpen(false); setConfirmClearText(''); setError('') }}>{t("取消")}</button>
            <button type="button" className="btn btn-error btn-sm rounded-lg" disabled={clearing || confirmClearText.trim() !== t('清空数据')} onClick={() => void confirmClearAll()}>{clearing ? <span className="loading loading-spinner loading-xs" /> : <Trash2 size={15} />}{t("确认清空")}</button>
          </div>
        </div>
      </Dialog>}
    </>
  )
}
