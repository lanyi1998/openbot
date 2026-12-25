import { t } from '../lib/i18n'
import { ArrowDown, Clock3, Copy, Pencil, Sparkles } from 'lucide-react'
import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { Bot, Message } from '../lib/types'
import { copyText, formatDate, formatTime } from '../lib/format'
import BotAvatar from './BotAvatar'
import AttachmentItem, { isImageAttachment } from './AttachmentItem'
import MarkdownContent from './MarkdownContent'
import TypingDots from './TypingDots'

interface ConversationProps {
  bot: Bot
  messages: Message[]
  streamSegments: string[]
  pendingRunId?: string
  streamRunId?: string
  generating: boolean
  hasOlder: boolean
  onLoadOlder: () => Promise<void>
  onResend: (messageId: string, content: string) => Promise<void>
  onNotify: (message: string) => void
  onPrompt: (prompt: string) => void
}

function MessageItem({ message, bot, onNotify, onMediaLoad, onResend, resendDisabled = false, live = false }: { message: Message; bot: Bot; onNotify: ConversationProps['onNotify']; onMediaLoad: () => void; onResend: ConversationProps['onResend']; resendDisabled?: boolean; live?: boolean }) {
  const [editing, setEditing] = useState(false)
  const [editText, setEditText] = useState(message.content)
  const [saving, setSaving] = useState(false)
  const editRef = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    if (!editing) return
    const input = editRef.current
    if (!input) return
    input.focus()
    input.style.height = 'auto'
    input.style.height = `${Math.min(input.scrollHeight, 180)}px`
  }, [editing, editText])
  if (message.role === 'event') {
    const [label, ...details] = message.content.split(' · ')
    const task = details.join(' · ')
    const failure = message.content.includes('Run ID：')
    return <div className="conversation-event flex flex-wrap items-center justify-center gap-1.5"><span className={failure ? 'text-error' : undefined}>{label}</span>{task && <span className={`inline-flex items-center gap-1 ${failure ? 'text-error' : ''}`}><Clock3 size={12} />{task}</span>}</div>
  }

  const isUser = message.role === 'user'
  const imageOnly = !message.content && !!message.attachments?.length && message.attachments.every(isImageAttachment)
  const copy = async () => {
    try {
      await copyText(message.content)
      onNotify(t('消息已复制'))
    } catch {
      onNotify(t('无法访问剪贴板，请手动复制文字'))
    }
  }
  const startEdit = () => {
    setEditText(message.content)
    setEditing(true)
  }
  const cancelEdit = () => {
    setEditing(false)
    setEditText(message.content)
  }
  const resend = async () => {
    if (saving) return
    const text = editText.trim()
    if (!text && !message.attachments?.length) return
    setSaving(true)
    try {
      await onResend(message.id, text)
      setEditing(false)
    } catch (error) {
      onNotify(error instanceof Error ? error.message : t('修改失败，请重试'))
    } finally {
      setSaving(false)
    }
  }

  const typingOnly = live && !message.content
  return (
    <div className={`chat ${isUser ? 'chat-end' : 'chat-start'} message-row group`}>
      <div className="sr-only">{isUser ? t('你') : bot.name} {formatTime(message.createdAt)}</div>
      {typingOnly ? <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div> : <div className={`chat-bubble message-bubble ${isUser ? 'user-bubble' : 'assistant-bubble'}${imageOnly ? ' bubble-image-only' : ''}${editing ? ' message-edit-bubble' : ''}`}>
        {!!message.attachments?.length && <div className="flex flex-wrap gap-2 mb-2">
          {message.attachments.map((file) => <AttachmentItem key={file.id} file={file} botId={bot.id} onNotify={onNotify} onMediaLoad={onMediaLoad} />)}
        </div>}
        {editing ? <div className="message-edit">
          <textarea ref={editRef} className="message-edit-input" rows={1} value={editText} placeholder={t("修改消息内容…")} aria-label={t("修改消息内容")} onChange={(event) => setEditText(event.target.value)} onKeyDown={(event) => {
            if (event.key === 'Escape') { event.preventDefault(); cancelEdit() }
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void resend() }
          }} />
          <div className="message-edit-actions">
            <button type="button" className="btn btn-xs rounded-full border-0 bg-white/20 text-white hover:bg-white/30" disabled={saving} onClick={cancelEdit}>{t("取消")}</button>
            <button type="button" className="btn btn-xs rounded-full border-0 bg-white text-[var(--bot-accent)] hover:bg-white/90" disabled={saving || (!editText.trim() && !message.attachments?.length)} onClick={() => void resend()}>{saving ? t('发送中…') : t('保存并重发')}</button>
          </div>
        </div> : message.content && <MarkdownContent content={message.content} mentions={[bot.name]} />}
      </div>}
      {live && !message.content ? null : message.content && <div className="chat-footer message-tools flex items-center gap-1.5 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity">
        <time className="text-[11px] text-base-content/45" dateTime={new Date(message.createdAt).toISOString()}>{formatTime(message.createdAt)}</time>
        <button className="btn btn-ghost btn-xs btn-circle text-base-content/50" onClick={() => void copy()} title={t("复制消息")} aria-label={t("复制消息")}><Copy size={13} /></button>
        {isUser && !message.pending && <button className="btn btn-ghost btn-xs btn-circle text-base-content/50" disabled={resendDisabled} onClick={startEdit} title={resendDisabled ? t('当前正在回复，请稍后再修改') : t('修改并重发')} aria-label={t("修改并重发")}><Pencil size={13} /></button>}
      </div>}
    </div>
  )
}

export default function Conversation({ bot, messages, streamSegments, pendingRunId, streamRunId, generating, hasOlder, onLoadOlder, onResend, onNotify, onPrompt }: ConversationProps) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const pinnedToBottom = useRef(true)
  const lastMessageId = useRef(messages.at(-1)?.id)
  const [showLatest, setShowLatest] = useState(false)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const scrollBefore = useRef<{ height: number; top: number; first: string } | null>(null)

  async function loadOlder() {
    const element = scrollRef.current
    if (!element || loadingOlder || !messages[0]) return
    scrollBefore.current = { height: element.scrollHeight, top: element.scrollTop, first: messages[0].id }
    setLoadingOlder(true)
    try { await onLoadOlder() }
    catch (error) { scrollBefore.current = null; onNotify(error instanceof Error ? error.message : t('无法加载历史消息')) }
    finally { setLoadingOlder(false) }
  }

  const scrollToBottom = useCallback((behavior: ScrollBehavior = 'auto') => {
    const element = scrollRef.current
    if (!element) return
    const bottom = Math.max(0, element.scrollHeight - element.clientHeight)
    if (Math.abs(element.scrollTop - bottom) > 1) element.scrollTo({ top: bottom, behavior })
  }, [])

  const onMediaLoad = useCallback(() => {
    if (pinnedToBottom.current) scrollToBottom()
  }, [scrollToBottom])

  useLayoutEffect(() => {
    pinnedToBottom.current = true
    scrollToBottom()
  }, [bot.id, scrollToBottom])

  useLayoutEffect(() => {
    const latest = messages.at(-1)
    if (latest?.role === 'user' && latest.id !== lastMessageId.current) pinnedToBottom.current = true
    lastMessageId.current = latest?.id
    const before = scrollBefore.current
    if (before && messages[0]?.id !== before.first && scrollRef.current) {
      scrollRef.current.scrollTop = before.top + scrollRef.current.scrollHeight - before.height
      scrollBefore.current = null
    } else if (pinnedToBottom.current) scrollToBottom()
  }, [messages, generating, streamSegments, pendingRunId, streamRunId, scrollToBottom])

  const onScroll = () => {
    const element = scrollRef.current
    if (!element) return
    const nearBottom = element.scrollHeight - element.scrollTop - element.clientHeight < 90
    pinnedToBottom.current = nearBottom
    setShowLatest(!nearBottom)
  }

  const lastReplies = useMemo(() => {
    const replies = new Map<string, string>()
    for (const message of messages) {
      if (message.runId && message.role === 'assistant' && message.content) replies.set(message.runId, message.id)
    }
    return replies
  }, [messages])
  const historyEntries = useMemo(() => messages.map((message, index) => {
    const previous = messages[index - 1]
    const sameRunReply = message.role === 'assistant' && !!message.runId && message.runId === previous?.runId
    const dateBreak = !previous || (!sameRunReply && (message.createdAt - previous.createdAt > 30 * 60_000 || formatDate(previous.createdAt) !== formatDate(message.createdAt)))
    const key = message.runId && lastReplies.get(message.runId) === message.id ? `reply-${message.runId}` : message.id
    return <div className="conversation-entry" key={key}>
      {dateBreak && <div className="date-divider"><span>{formatDate(message.createdAt)} {formatTime(message.createdAt)}</span></div>}
      <MessageItem message={message} bot={bot} onNotify={onNotify} onMediaLoad={onMediaLoad} onResend={onResend} resendDisabled={generating} />
    </div>
  }), [messages, lastReplies, bot, onNotify, onMediaLoad, onResend, generating])

  const liveSegments = streamSegments.filter((segment) => segment.trim() !== '')
  const replyRunId = liveSegments.length ? streamRunId ?? pendingRunId : pendingRunId ?? streamRunId
  const replyAnchor = replyRunId ? messages.find((message) => message.runId === replyRunId && message.role === 'user') : undefined
  const hasSavedReply = !!replyRunId && lastReplies.has(replyRunId)
  const liveEntries = liveSegments.map((content, index) => <div className="conversation-entry" key={`live-${replyRunId}-${index}`}>
    <MessageItem message={{ id: `live-${replyRunId}-${index}`, runId: replyRunId, role: 'assistant', content, createdAt: replyAnchor?.createdAt ?? messages.at(-1)?.createdAt ?? Date.now() }} bot={bot} onNotify={onNotify} onMediaLoad={onMediaLoad} onResend={onResend} />
  </div>)
  if (generating && !hasSavedReply && (replyAnchor || liveSegments.length > 0)) {
    liveEntries.push(<div className="conversation-entry" key={`typing-${replyRunId}`}>
      <MessageItem message={{ id: `typing-${replyRunId}`, runId: replyRunId, role: 'assistant', content: '', createdAt: replyAnchor?.createdAt ?? messages.at(-1)?.createdAt ?? Date.now() }} bot={bot} live onNotify={onNotify} onMediaLoad={onMediaLoad} onResend={onResend} />
    </div>)
  }
  const entries = [...historyEntries, ...liveEntries]

  return (
    <div className="relative min-h-0 flex-1">
      <div className="conversation-scroll h-full overflow-y-auto overflow-x-hidden" ref={scrollRef} onScroll={onScroll}>
        {messages.length ? <div className="conversation-inner w-full">
          {hasOlder && <button type="button" disabled={loadingOlder} className="btn btn-ghost btn-sm self-center rounded-full text-base-content/60" onClick={() => void loadOlder()}>{loadingOlder ? t('加载中…') : t('加载更早的消息')}</button>}
          {entries}
        </div> : <div className="flex h-full min-h-[280px] items-center justify-center px-6 py-10 text-center">
          <div className="max-w-md">
            <BotAvatar bot={bot} size="lg" />
            <h2 className="text-2xl font-semibold mt-5 mb-2">{t("你好，我是")}{bot.name}</h2>
            <p className="text-sm text-base-content/60 leading-relaxed">{bot.description || t('有什么想聊的，或者需要我帮你完成的任务？')}</p>
            <div className="mt-7 grid gap-2 sm:grid-cols-2">
              <button className="btn btn-ghost h-auto min-h-12 rounded-xl border border-base-300 justify-start text-left font-medium text-sm px-3" onClick={() => onPrompt(t('帮我梳理一下今天的任务'))}><Clock3 size={17} className="text-primary" />{t("梳理今日任务")}</button>
              <button className="btn btn-ghost h-auto min-h-12 rounded-xl border border-base-300 justify-start text-left font-medium text-sm px-3" onClick={() => onPrompt(t('你可以帮我做什么？'))}><Sparkles size={17} className="text-primary" />{t("了解你的能力")}</button>
            </div>
          </div>
        </div>}
      </div>
      {showLatest && <button className="btn btn-circle btn-sm absolute bottom-3 left-1/2 -translate-x-1/2 bg-base-100 border-base-300 shadow-md" onClick={() => { pinnedToBottom.current = true; scrollToBottom('smooth') }} title={t("跳到最新消息")} aria-label={t("跳到最新消息")}><ArrowDown size={18} /></button>}
    </div>
  )
}
