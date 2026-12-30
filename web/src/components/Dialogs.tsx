import { t } from '../lib/i18n'
import { AudioLines, Check, Copy, Mic, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import type { Bot, BotForm, BotIcon, Message } from '../lib/types'
import BotChannels from './BotChannels'
import { api } from '../lib/api'
import { useChatStore } from '../store/chatStore'
import { copyText } from '../lib/format'
import BotAvatar, { defaultBotAvatar, qqAvatars, qqAvatarUrl, resolveBotAvatarIcon } from './BotAvatar'

interface DialogProps {
  title: string
  id: string
  onClose: () => void
  children: ReactNode
  wide?: boolean
}

export function Dialog({ title, id, onClose, children, wide }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    if (ref.current && !ref.current.open) ref.current.showModal()
  }, [])

  return (
    <dialog ref={ref} id={id} className="modal" onClose={onClose} aria-labelledby={`${id}-title`}>
      <div className={`modal-box max-h-[90vh] overflow-y-auto rounded-[22px] border border-base-300 p-6 shadow-xl ${wide ? 'max-w-[calc(100vw-2rem)] sm:max-w-[820px]' : 'max-w-[450px]'}`}>
        <div className="flex items-center justify-between gap-4 mb-5">
          <h2 id={`${id}-title`} className="text-xl font-semibold tracking-tight">{title}</h2>
          <button className="btn btn-ghost btn-circle btn-sm text-base-content/60" onClick={() => ref.current?.close()} title={t("关闭")} aria-label={t("关闭")}><X size={20} /></button>
        </div>
        {children}
      </div>
      <form method="dialog" className="modal-backdrop"><button aria-label={t("关闭弹窗")}>{t("关闭")}</button></form>
    </dialog>
  )
}

const defaultForm: BotForm = { name: '', description: '', color: 'amber', icon: defaultBotAvatar }

export function BotEditor({ bot, onSave, onClose, onDelete }: { bot?: Bot; onSave: (form: BotForm) => Promise<string | void>; onClose: () => void; onDelete?: () => Promise<void> }) {
  const token = useChatStore((state) => state.session?.token)
  const profile = useChatStore((state) => state.profile)
  const [form, setForm] = useState<BotForm>(bot ? { name: bot.name, description: bot.description, color: bot.color, icon: resolveBotAvatarIcon(bot.icon) } : defaultForm)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [modelId, setModelId] = useState('')
  const [llmLoading, setLlmLoading] = useState(!!bot)
  const [createdBotId, setCreatedBotId] = useState('')
  const botId = bot?.id
  useEffect(() => {
    if (!token) { setLlmLoading(false); return }
    if (!botId) { setModelId(''); setLlmLoading(false); return }
    let active = true
    api.botLLM(token, botId).then((view) => {
      if (active) setModelId(view.llmId ?? '')
    }).catch(() => {
      if (active) setError(t('无法加载模型配置'))
    }).finally(() => {
      if (active) setLlmLoading(false)
    })
    return () => { active = false }
  }, [botId, token])
  async function perform(action: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    setError('')
    try { await action() }
    catch (err) { setError(err instanceof Error ? err.message : t('操作失败，请重试')) }
    finally { setBusy(false) }
  }
  const update = (value: Partial<BotForm>) => setForm((current) => ({ ...current, ...value }))
  async function submit() {
    await perform(async () => {
      if (!token) throw new Error(t('登录已失效，请重新登录'))
      if (bot) {
        await api.saveBotLLM(token, bot.id, { llmId: modelId })
        await onSave({ ...form, name: form.name.trim(), description: form.description.trim() })
        onClose()
        return
      }
      let targetId = createdBotId
      if (!targetId) {
        const created = await onSave({ ...form, name: form.name.trim(), description: form.description.trim() })
        targetId = typeof created === 'string' ? created : ''
        if (!targetId) throw new Error(t('创建 Bot 失败'))
        setCreatedBotId(targetId)
      }
      if (modelId) await api.saveBotLLM(token, targetId, { llmId: modelId })
      onClose()
    })
  }
  const selectedLLM = (profile?.llms ?? []).find((item) => item.id === modelId)
  const modelHint = llmLoading ? t('正在加载模型配置…')
    : selectedLLM ? t("使用「{0}」（{1}），密钥仅保存在服务端，不会写入 Bot。", selectedLLM.name, selectedLLM.model)
      : t('使用平台默认模型；自定义 LLM 可在个人设置中添加和配置。')
  return (
    <Dialog id="bot-editor" title={bot ? t('Bot 设置') : t('新建 Bot')} onClose={onClose} wide>
      <form onSubmit={(event) => { event.preventDefault(); if (form.name.trim()) void submit() }}>
        <div className="grid gap-5 sm:grid-cols-[210px_minmax(0,1fr)]">
          <div className="rounded-2xl border border-base-300 bg-base-200/30 p-4">
            <div className="flex flex-col items-center text-center">
              <BotAvatar bot={form} size="lg" />
              <p className="mt-3 w-full truncate font-semibold">{form.name || t('新的 Bot')}</p>
              <p className="mt-1 line-clamp-2 w-full text-sm text-base-content/55">{form.description || t('自定义你的专属助手')}</p>
            </div>
          </div>
          <div className="min-w-0 grid content-start gap-4">
            <div>
              <label className="block mb-1.5 text-sm font-medium" htmlFor="bot-name">{t("名称")}</label>
              <input id="bot-name" autoFocus required maxLength={30} className="input w-full rounded-xl border-base-300 shadow-none" value={form.name} placeholder={t("例如：旅行规划助手")} onChange={(event) => update({ name: event.target.value })} />
            </div>
            <div>
              <label className="block mb-1.5 text-sm font-medium" htmlFor="bot-description">{t("简介")}</label>
              <textarea id="bot-description" rows={2} maxLength={160} className="textarea w-full rounded-xl border-base-300 shadow-none resize-none" value={form.description} placeholder={t("描述它可以帮助你完成什么")} onChange={(event) => update({ description: event.target.value })} />
            </div>
            <div className="rounded-2xl border border-base-300 bg-base-200/40 p-4">
              <label className="block text-sm font-medium" htmlFor="bot-model-source">{t("模型")}</label>
              <p className="mt-0.5 text-xs text-base-content/55">{t("选择此 Bot 使用的模型接口")}</p>
              <select id="bot-model-source" className="select mt-3 w-full rounded-xl border-base-300 shadow-none" value={modelId} disabled={llmLoading || busy} onChange={(event) => setModelId(event.target.value)}>
                <option value="">{t("系统模型")}</option>
                {(profile?.llms ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}（{item.model}）</option>)}
                {modelId && !selectedLLM && <option value={modelId}>{t("已保存的 LLM")}</option>}
              </select>
              <p className="mt-2 text-xs leading-5 text-base-content/50">{modelHint}</p>
            </div>
          </div>
        </div>
        {bot && token && <BotChannels key={bot.id} token={token} botId={bot.id} />}
        <div className="mt-5">
          <p className="mb-3 text-sm font-medium">{t("选择头像")}</p>
          <div className="grid max-h-[220px] grid-cols-5 gap-2.5 overflow-y-auto pr-1 sm:grid-cols-8">
            {qqAvatars.map((icon) => (
              <button key={icon} type="button" className={`rounded-full p-0.5 transition ${form.icon === icon ? 'ring-2 ring-primary ring-offset-1 ring-offset-base-100' : 'hover:ring-1 hover:ring-base-300'}`} title={t("选择头像")} aria-label={t("选择头像")} aria-pressed={form.icon === icon} onClick={() => update({ icon: icon as BotIcon })}>
                <img src={qqAvatarUrl(icon)} alt="" loading="lazy" draggable={false} className="aspect-square w-full rounded-full bg-white object-cover" />
              </button>
            ))}
          </div>
        </div>
        {error && <p role="alert" className="mt-4 text-sm text-error">{error}</p>}
        <div className="mt-6 flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
          {bot && onDelete && <button type="button" disabled={busy} className="btn btn-ghost rounded-xl text-error mr-auto" onClick={() => { if (window.confirm(t("删除 {0} 及其所有对话、记忆和私有文件？", bot.name))) void perform(onDelete) }}>{t("删除 Bot")}</button>}
          <button className="btn btn-ghost rounded-xl" type="button" onClick={onClose}>{t("取消")}</button>
          <button className="btn btn-primary rounded-xl" type="submit" disabled={busy || !form.name.trim()}>{busy ? t('处理中…') : bot ? t('保存修改') : t('创建 Bot')}</button>
        </div>
      </form>
    </Dialog>
  )
}

export function ShareDialog({ bot, messages, onClose, onNotify }: { bot: Bot; messages: Message[]; onClose: () => void; onNotify: (message: string) => void }) {
  const text = t("# 与 {0} 的对话\n\n{1}", bot.name, messages.map((message) => {
    if (message.role === 'event') return `_${message.content}_`
    const attachments = message.attachments?.map((file) => t("附件：{0}", file.name)).join('\n')
    return `**${message.role === 'user' ? t('我') : bot.name}**\n\n${[message.content, attachments].filter(Boolean).join('\n\n')}`
  }).join('\n\n---\n\n'))
  const [copied, setCopied] = useState(false)

  async function copyConversation() {
    try {
      await copyText(text)
      setCopied(true)
      onNotify(t('对话已复制'))
    } catch {
      onNotify(t('剪贴板不可用，可以在上方手动选择并复制'))
    }
  }

  return <Dialog id="share-conversation" title={t("分享对话")} onClose={onClose}>
    <div className="flex items-center gap-3 mb-3"><BotAvatar bot={bot} /><div><p className="font-semibold">{bot.name}</p><p className="text-xs text-base-content/55 mt-1">{messages.filter((message) => message.role !== 'event').length} {t("条消息")}</p></div></div>
    <p className="text-sm text-base-content/60 leading-6 mb-3">{t("复制当前对话的 Markdown 文本，分享到其他应用。")}</p>
    <textarea readOnly className="textarea w-full h-44 rounded-xl bg-base-200 border-base-300 text-xs leading-5" value={text} aria-label={t("对话分享文本")} />
    <button className="btn btn-primary rounded-xl w-full mt-4" onClick={() => void copyConversation()}>{copied ? <Check size={18} /> : <Copy size={18} />}{copied ? t('已复制') : t('复制对话')}</button>
  </Dialog>
}

export function VoiceDialog({ mode, onClose }: { mode: 'input' | 'chat'; onClose: () => void }) {
  const Icon = mode === 'input' ? Mic : AudioLines
  return <Dialog id="voice-preview" title={mode === 'input' ? t('语音输入') : t('语音对话')} onClose={onClose}>
    <div className="py-5 text-center">
      <span className="mx-auto grid size-20 place-items-center rounded-full bg-primary/10 text-primary"><Icon size={36} /></span>
      <p className="mt-5 text-base font-semibold">{t("语音服务待接入")}</p>
      <p className="mx-auto mt-2 max-w-xs text-sm leading-6 text-base-content/60">{t("当前为本地前端演示。连接语音服务后即可使用此功能，先使用文字继续对话吧。")}</p>
    </div>
    <button className="btn btn-primary rounded-xl w-full mt-3" onClick={onClose}>{t("返回对话")}</button>
  </Dialog>
}
