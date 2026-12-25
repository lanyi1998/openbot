import { listSeparator, t } from '../lib/i18n'
import { ArrowDown, Download, FileText, Image as ImageIcon, Lock, UsersRound } from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { api } from '../lib/api'
import { formatDate, formatFileSize, formatTime } from '../lib/format'
import type { Attachment, BotColor, BotIcon, ShareMessage, ShareMeta, ShareStreamEvent } from '../lib/types'
import BotAvatar, { getBotPalette } from './BotAvatar'
import MarkdownContent from './MarkdownContent'
import TypingDots from './TypingDots'
import LanguageToggle from './LanguageToggle'

interface LiveTurn {
  turnId: string
  botId: string
  botName: string
  kind?: string
  content: string
  done: boolean
  status?: string
  error?: string
  messageId?: number
}

const rasterTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

function ShareAttachment({ token, file }: { token: string; file: Attachment }) {
  const image = rasterTypes.has(file.contentType ?? '')
  const [url, setUrl] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)
  const [viewer, setViewer] = useState(false)

  useEffect(() => {
    if (!image) return
    let active = true
    let objectUrl = ''
    api.shareAttachment(token, file.id, true).then((blob) => {
      if (!active) return
      objectUrl = URL.createObjectURL(blob)
      setUrl(objectUrl)
    }).catch(() => { if (active) setFailed(true) })
    return () => {
      active = false
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [token, file.id, image])

  useEffect(() => {
    if (!viewer) return
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setViewer(false) }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [viewer])

  async function download() {
    try {
      const blob = await api.shareAttachment(token, file.id)
      const objectUrl = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = objectUrl
      link.download = file.name
      document.body.appendChild(link)
      link.click()
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
    } catch { /* ignore failed attachment download */ }
  }

  return (
    <div className={image ? 'message-image-attachment' : 'message-file-attachment'}>
      {image && <button type="button" className="attachment-preview" onClick={() => { if (url && !failed) setViewer(true) }} aria-label={t("查看 {0}", file.name)}>
        {url && !failed ? <img src={url} alt={file.name} /> : <div className="attachment-placeholder"><ImageIcon size={24} strokeWidth={1.5} /><span className="text-xs">{failed ? t('无法预览图片') : t('图片')}</span></div>}
      </button>}
      {viewer && url && <div className="attachment-viewer" role="dialog" aria-modal="true" onClick={() => setViewer(false)}>
        <div className="attachment-viewer-actions">
          <button type="button" onClick={(event) => { event.stopPropagation(); void download() }} aria-label={t("下载图片")} title={t("下载图片")}><Download size={20} /></button>
          <button type="button" onClick={(event) => { event.stopPropagation(); setViewer(false) }} aria-label={t("关闭预览")} title={t("关闭预览")}>×</button>
        </div>
        <img src={url} alt={file.name} onClick={(event) => event.stopPropagation()} />
      </div>}
      {!image && <button type="button" className="attachment-message w-full text-left" onClick={() => void download()} title={t("下载 {0}", file.name)}>
        <FileText size={20} className="shrink-0" strokeWidth={1.7} />
        <span className="min-w-0 flex-1"><span className="block max-w-[220px] truncate font-medium">{file.name}</span><span className="block text-[11px] opacity-65">{formatFileSize(file.size)}</span></span>
        <Download size={17} className="shrink-0" strokeWidth={1.8} />
      </button>}
    </div>
  )
}

export default function ShareViewer({ token }: { token: string }) {
  const [meta, setMeta] = useState<ShareMeta | null>(null)
  const [messages, setMessages] = useState<ShareMessage[]>([])
  const [liveText, setLiveText] = useState('')
  const [liveTurns, setLiveTurns] = useState<LiveTurn[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [hasOlder, setHasOlder] = useState(false)
  const [showLatest, setShowLatest] = useState(false)
  const scrollRef = useRef<HTMLDivElement>(null)
  const pinned = useRef(true)
  const metaRef = useRef<ShareMeta | null>(null)
  const streamRef = useRef<{ runId: string; controller: AbortController } | null>(null)

  function stopStream() {
    streamRef.current?.controller.abort()
    streamRef.current = null
  }

  useEffect(() => {
    let stopped = false
    let timer: number | undefined
    function watch(runId: string, targetType: ShareMeta['targetType']) {
      if (streamRef.current?.runId === runId) return
      streamRef.current?.controller.abort()
      const controller = new AbortController()
      streamRef.current = { runId, controller }
      setLiveText('')
      setLiveTurns([])
      const handle = (event: ShareStreamEvent) => {
        if (streamRef.current?.controller !== controller) return
        if (targetType === 'bot') {
          if (event.delta) setLiveText((value) => value + event.delta)
          if (event.done) {
            setLiveText('')
            streamRef.current = null
          }
          return
        }
        if (event.type === 'turn_start' && event.turnId) {
          setLiveTurns((turns) => turns.some((turn) => turn.turnId === event.turnId) ? turns : [...turns, { turnId: event.turnId!, botId: event.botId ?? '', botName: event.botName ?? 'Bot', kind: event.kind, content: '', done: false }])
        } else if (event.type === 'turn_delta' && event.turnId) {
          setLiveTurns((turns) => turns.map((turn) => turn.turnId === event.turnId ? { ...turn, content: turn.content + (event.delta ?? '') } : turn))
        } else if (event.type === 'turn_end' && event.turnId) {
          setLiveTurns((turns) => turns.map((turn) => turn.turnId === event.turnId ? { ...turn, done: true, status: event.status, error: event.error, messageId: event.messageId } : turn))
        } else if (event.type === 'run_end') {
          streamRef.current = null
        }
      }
      void api.streamShare(token, runId, handle, controller.signal).catch(() => {}).finally(() => {
        if (streamRef.current?.controller === controller) streamRef.current = null
      })
    }
    async function load() {
      if (stopped) return
      try {
        const [nextMeta, nextMessages] = await Promise.all([api.shareMeta(token), api.shareMessages(token)])
        if (stopped) return
        metaRef.current = nextMeta
        setMeta(nextMeta)
        setMessages((current) => {
          const first = nextMessages[0]
          if (!first) return nextMessages
          const older = current.filter((message) => Number(message.id) < Number(first.id))
          return [...older, ...nextMessages]
        })
        setHasOlder(nextMessages.length === 100)
        setError('')
        if (nextMeta.activeRun?.id) watch(nextMeta.activeRun.id, nextMeta.targetType)
        else {
          stopStream()
          setLiveText('')
          setLiveTurns([])
        }
      } catch (err) {
        if (stopped) return
        setError(err instanceof Error ? err.message : t('无法加载分享内容'))
      } finally {
        if (!stopped) {
          setLoading(false)
          timer = window.setTimeout(() => void load(), 1200)
        }
      }
    }
    void load()
    return () => {
      stopped = true
      window.clearTimeout(timer)
      stopStream()
    }
  }, [token])

  const scrollToBottom = (behavior: ScrollBehavior = 'auto') => {
    const element = scrollRef.current
    if (element) element.scrollTo({ top: element.scrollHeight, behavior })
  }

  useLayoutEffect(() => {
    pinned.current = true
    scrollToBottom()
  }, [meta?.targetType, meta?.targetName])

  useLayoutEffect(() => {
    if (pinned.current) scrollToBottom()
  }, [messages, liveText, liveTurns])

  async function loadOlder() {
    const first = messages[0]
    if (!first || loadingOlder) return
    setLoadingOlder(true)
    try {
      const older = await api.shareMessages(token, first.id)
      setMessages((current) => {
        const existing = new Set(current.map((message) => message.id))
        return [...older.filter((message) => !existing.has(message.id)), ...current]
      })
      setHasOlder(older.length === 100)
    } catch { /* keep current messages */ }
    finally { setLoadingOlder(false) }
  }

  const palette = useMemo(() => {
    if (!meta) return getBotPalette('amber')
    if (meta.targetType === 'bot') return getBotPalette(meta.bot?.color ?? 'amber')
    const color = meta.group?.members[0]?.color ?? 'amber'
    return getBotPalette(color)
  }, [meta])

  const memberMap = useMemo(() => {
    const map = new Map<string, { name: string; color: BotColor; icon: BotIcon; description: string }>()
    for (const member of meta?.group?.members ?? []) map.set(member.botId, member)
    return map
  }, [meta])

  const mentionNames = useMemo(() => meta?.targetType === 'group' ? (meta.group?.members.map((member) => member.name) ?? []) : meta?.targetName ? [meta.targetName] : [], [meta])
  const persistedIds = useMemo(() => new Set(messages.map((message) => message.id)), [messages])
  const visibleLiveTurns = liveTurns.filter((turn) => !turn.messageId || !persistedIds.has(String(turn.messageId)))

  if (loading) return <div className="flex h-dvh items-center justify-center bg-[#f8f8f8] text-sm text-base-content/55"><span className="loading loading-spinner loading-sm" />{t("正在加载分享内容…")}</div>
  if (error && !meta) return <div className="flex h-dvh items-center justify-center bg-[#f8f8f8] p-6 text-center"><div><h1 className="text-lg font-semibold">{t("无法查看分享")}</h1><p className="mt-2 text-sm text-base-content/55">{error === t('该资源已不存在') ? t('分享链接无效或已被取消') : error}</p></div></div>

  const title = meta?.targetName ?? t('分享对话')
  const isGroup = meta?.targetType === 'group'
  const activeRun = meta?.activeRun
  let lastDate = ''

  return (
    <div className="flex h-dvh flex-col bg-[#f8f8f8] text-base-content" style={{ '--bot-accent': palette.accent, '--bot-color': palette.background } as CSSProperties}>
      <header className="flex shrink-0 items-center justify-center gap-3 border-b border-base-200 bg-white px-4 py-3">
        <div className="flex min-w-0 items-center gap-2 rounded-full border border-base-200 bg-white px-3 py-1.5 shadow-sm">
          {isGroup ? <span className="grid size-6 shrink-0 place-items-center rounded-full bg-primary/10 text-primary"><UsersRound size={14} /></span> : <BotAvatar bot={{ color: (meta?.bot?.color ?? 'amber') as BotColor, icon: (meta?.bot?.icon ?? 'qq-animal-01') as BotIcon }} size="sm" />}
          <span className="min-w-0 truncate text-sm font-semibold">{title}</span>
          <span className="badge badge-ghost badge-xs shrink-0">{t("只读分享")}</span>
        </div>
        <LanguageToggle />
      </header>
      <div className="relative min-h-0 flex-1">
        <div ref={scrollRef} className="conversation-scroll h-full overflow-y-auto overflow-x-hidden" onScroll={(event) => {
          const element = event.currentTarget
          pinned.current = element.scrollHeight - element.scrollTop - element.clientHeight < 90
          setShowLatest(!pinned.current)
        }}>
          <div className="conversation-inner mx-auto w-full max-w-4xl">
            {hasOlder && <button type="button" className="btn btn-ghost btn-sm self-center rounded-full text-base-content/60" disabled={loadingOlder} onClick={() => void loadOlder()}>{loadingOlder ? t('加载中…') : t('加载更早的消息')}</button>}
            {messages.map((message) => {
              const date = new Date(message.createdAt).toDateString()
              const showDate = date !== lastDate
              lastDate = date
              const dateDivider = showDate ? <div className="date-divider"><span>{formatDate(message.createdAt)} {formatTime(message.createdAt)}</span></div> : null
              if (isGroup && message.senderType === 'system' && !message.senderBotId) {
                return <div key={message.id} className="conversation-entry">{dateDivider}<div className="conversation-event flex flex-wrap items-center justify-center gap-1.5"><span>{message.content}</span></div></div>
              }
              if (isGroup && (message.senderType === 'bot' || message.senderType === 'system')) {
                const member = memberMap.get(message.senderBotId ?? '')
                const sender = { color: (member?.color ?? 'slate') as BotColor, icon: (member?.icon ?? 'qq-animal-01') as BotIcon }
                const senderName = member?.name ?? message.senderName ?? 'Bot'
                const recipientIds = message.recipientBotIds?.length ? message.recipientBotIds : message.recipientBotId ? [message.recipientBotId] : []
                const recipientNames = recipientIds.filter((botId) => botId && botId !== message.senderBotId).map((botId) => memberMap.get(botId)?.name ?? botId)
                const isPrivate = message.visibility === 'private'
                return <div key={message.id} className="conversation-entry">{dateDivider}
                  <div className="chat chat-start message-row group">
                    <div className="mb-1 flex items-center gap-1.5 text-xs text-base-content/55"><BotAvatar bot={sender} size="sm" /><span>{senderName}</span>{isPrivate && <span className="badge badge-ghost badge-xs gap-1 text-[10px] font-normal text-base-content/55"><Lock size={10} />{t("私密")}{recipientNames.length ? ` → ${recipientNames.join(listSeparator())}` : ''}</span>}</div>
                    <div className={`chat-bubble message-bubble assistant-bubble${isPrivate ? ' private-bubble' : ''}`}>
                      {!!message.attachments?.length && <div className="mb-2 flex flex-wrap gap-2">{message.attachments.map((file) => <ShareAttachment key={file.id} token={token} file={file} />)}</div>}
                      {message.content && <MarkdownContent content={message.content} mentions={mentionNames} />}
                    </div>
                    <div className="chat-footer message-tools"><time className="text-[11px] text-base-content/45">{formatTime(message.createdAt)}</time></div>
                  </div>
                </div>
              }
              const isUser = isGroup ? message.senderType === 'user' : message.role === 'user'
              if (!isGroup && message.role === 'event') {
                return <div key={message.id} className="conversation-entry">{dateDivider}<div className="conversation-event flex flex-wrap items-center justify-center gap-1.5"><span>{message.content}</span></div></div>
              }
              return <div key={message.id} className="conversation-entry">{dateDivider}
                <div className={`chat ${isUser ? 'chat-end' : 'chat-start'} message-row group`}>
                  <div className={`chat-bubble message-bubble ${isUser ? 'user-bubble' : 'assistant-bubble'}`}>
                    {!!message.attachments?.length && <div className="mb-2 flex flex-wrap gap-2">{message.attachments.map((file) => <ShareAttachment key={file.id} token={token} file={file} />)}</div>}
                    {message.content && <MarkdownContent content={message.content} mentions={mentionNames} />}
                  </div>
                  <div className="chat-footer message-tools"><time className="text-[11px] text-base-content/45">{formatTime(message.createdAt)}</time></div>
                </div>
              </div>
            })}
            {!isGroup && activeRun && (
              <div className="conversation-entry">
                <div className="chat chat-start message-row group">
                  {!liveText ? <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div> : <>
                    <div className="chat-bubble message-bubble assistant-bubble"><MarkdownContent content={liveText} mentions={mentionNames} /></div>
                    <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div>
                  </>}
                </div>
              </div>
            )}
            {isGroup && activeRun && (
              visibleLiveTurns.length > 0 ? visibleLiveTurns.map((turn) => {
                const member = memberMap.get(turn.botId)
                const sender = { color: (member?.color ?? 'slate') as BotColor, icon: (member?.icon ?? 'qq-animal-01') as BotIcon }
                const senderName = member?.name ?? turn.botName
                return <div className="conversation-entry" key={turn.turnId}>
                  <div className="chat chat-start message-row group">
                    <div className="mb-1 flex items-center gap-1.5 text-xs text-base-content/55"><BotAvatar bot={sender} size="sm" /><span>{senderName}</span></div>
                    {!turn.content && !turn.done ? <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div> : <>
                      <div className="chat-bubble message-bubble assistant-bubble">
                        {turn.content && <MarkdownContent content={turn.content} mentions={mentionNames} />}
                        {turn.done && turn.status === 'failed' && <p className="mt-1 text-xs text-error">{turn.error || t('该 Bot 未能完成回复')}</p>}
                      </div>
                      {turn.content && !turn.done && <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div>}
                    </>}
                  </div>
                </div>
              }) : <div className="conversation-entry"><div className="chat chat-start message-row"><div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div></div></div>
            )}
          </div>
        </div>
        {showLatest && <button className="btn btn-circle btn-sm absolute bottom-3 left-1/2 -translate-x-1/2 border-base-300 bg-base-100 shadow-md" onClick={() => { pinned.current = true; scrollToBottom('smooth') }} title={t("跳到最新消息")} aria-label={t("跳到最新消息")}><ArrowDown size={18} /></button>}
      </div>
      <footer className="shrink-0 border-t border-base-200 bg-white px-4 py-2 text-center text-xs text-base-content/45">{t("只读分享 · 实时更新 · 不能发送消息")}</footer>
    </div>
  )
}
