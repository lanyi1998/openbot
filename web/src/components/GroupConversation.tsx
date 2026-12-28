import RoutineMessage from './RoutineMessage'
import { groupTimeline } from '../lib/groupTimeline'
import { listSeparator, t } from '../lib/i18n'
import { Lock } from 'lucide-react'
import { useLayoutEffect, useMemo, useRef } from 'react'
import type { Bot, BotColor, BotIcon, GroupChat, GroupMessage, LiveGroupTurn } from '../lib/types'
import { formatDate, formatTime } from '../lib/format'
import BotAvatar from './BotAvatar'
import AttachmentItem, { isImageAttachment } from './AttachmentItem'
import MarkdownContent from './MarkdownContent'
import TypingDots from './TypingDots'

interface GroupConversationProps {
  group: GroupChat
  bots: Bot[]
  messages: GroupMessage[]
  liveTurns: LiveGroupTurn[]
  generating: boolean
  onNotify: (message: string) => void
}

function fallbackBot(group: GroupChat, botId?: string, name?: string): Bot {
  const member = group.members.find((item) => item.botId === botId)
  return {
    id: botId ?? 'group-bot',
    name: member?.name ?? name ?? 'Bot',
    description: member?.description ?? '',
    color: (member?.color ?? 'slate') as BotColor,
    icon: (member?.icon ?? 'qq-animal-01') as BotIcon,
    createdAt: 0,
  }
}

export default function GroupConversation({ group, bots, messages, liveTurns, generating, onNotify }: GroupConversationProps) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const pinned = useRef(true)
  const resolved = useMemo(() => {
    const byId = new Map<string, Bot>()
    for (const bot of bots) byId.set(bot.id, bot)
    return (botId?: string, name?: string) => {
      if (botId) {
        const existing = byId.get(botId)
        if (existing) return existing
      }
      return fallbackBot(group, botId, name)
    }
  }, [bots, group])

  const scrollToBottom = () => {
    const element = scrollRef.current
    if (element) element.scrollTo({ top: element.scrollHeight })
  }

  useLayoutEffect(() => { pinned.current = true; scrollToBottom() }, [group.id])
  useLayoutEffect(() => {
    if (pinned.current) scrollToBottom()
  }, [messages, liveTurns, generating])

  const onScroll = () => {
    const element = scrollRef.current
    if (!element) return
    pinned.current = element.scrollHeight - element.scrollTop - element.clientHeight < 90
  }

  const mentionNames = useMemo(() => group.members.map((member) => member.name), [group.members])
  const timeline = groupTimeline(messages, liveTurns)

  return (
    <div className="relative min-h-0 flex-1">
      <div className="conversation-scroll h-full overflow-y-auto overflow-x-hidden" ref={scrollRef} onScroll={onScroll}>
        {timeline.length ? <div className="conversation-inner w-full">
          {timeline.map((message, index) => {
            if ('botName' in message) {
              const turn = message
              const sender = resolved(turn.botId, turn.botName)
              return <div className="conversation-entry" key={`${turn.turnId}-${turn.segment}`}>
                <div className="chat chat-start message-row group">
                  <div className="mb-1 flex items-center gap-1.5 text-xs text-base-content/55"><BotAvatar bot={sender} size="sm" /><span>{sender.name}</span>{turn.kind === 'coordinator' && <span className="badge badge-ghost badge-xs">{t("主持")}</span>}</div>
                  {!turn.content && !turn.done ? <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div> : <>
                    <div className="chat-bubble message-bubble assistant-bubble">
                      {turn.content && <MarkdownContent content={turn.content} mentions={mentionNames} />}
                      {turn.done && turn.status === 'failed' && <p className="mt-1 text-xs text-error">{turn.error || t('该 Bot 未能完成回复')}</p>}
                    </div>
                    {turn.content && !turn.done && <div className="chat-bubble message-bubble assistant-bubble"><TypingDots /></div>}
                  </>}
                </div>
              </div>
            }
            const previous = timeline[index - 1]
            const dateBreak = !previous || message.createdAt - previous.createdAt > 30 * 60_000 || formatDate(previous.createdAt) !== formatDate(message.createdAt)
            if (message.type === 'routine' || (message.senderType === 'system' && !message.senderBotId)) {
              return <div className="conversation-entry" key={message.id}>
                {dateBreak && <div className="date-divider"><span>{formatDate(message.createdAt)} {formatTime(message.createdAt)}</span></div>}
                {message.type === 'routine' ? <RoutineMessage content={message.content} /> : <div className="conversation-event flex flex-wrap items-center justify-center gap-1.5"><span>{message.content}</span></div>}
              </div>
            }
            const isUser = message.senderType === 'user'
            const sender = isUser ? undefined : resolved(message.senderBotId, message.senderName)
            const recipientIds = message.recipientBotIds?.length ? message.recipientBotIds : message.recipientBotId ? [message.recipientBotId] : []
            const recipientNames = recipientIds.filter((botId) => botId && botId !== message.senderBotId).map((botId) => resolved(botId).name)
            const isPrivate = message.visibility === 'private' || message.visibility === 'internal'
            const imageOnly = isUser && !message.content && !!message.attachments?.length && message.attachments.every(isImageAttachment)
            return <div className="conversation-entry" key={message.id}>
              {dateBreak && <div className="date-divider"><span>{formatDate(message.createdAt)} {formatTime(message.createdAt)}</span></div>}
              <div className={`chat ${isUser ? 'chat-end' : 'chat-start'} message-row group`}>
                {sender && <div className="mb-1 flex items-center gap-1.5 text-xs text-base-content/55"><BotAvatar bot={sender} size="sm" /><span>{sender.name}</span>{isPrivate && <span className="badge badge-ghost badge-xs gap-1 text-[10px] font-normal text-base-content/55"><Lock size={10} />{t("私密")}{recipientNames.length ? ` → ${recipientNames.join(listSeparator())}` : ''}</span>}</div>}
                <div className={`chat-bubble message-bubble ${isUser ? 'user-bubble' : 'assistant-bubble'}${isPrivate ? ' private-bubble' : ''}${imageOnly ? ' bubble-image-only' : ''}`}>
                  {!!message.attachments?.length && <div className="flex flex-wrap gap-2 mb-2">
                    {message.attachments.map((file) => <AttachmentItem key={file.id} file={file} groupId={group.id} onNotify={onNotify} onMediaLoad={() => { if (pinned.current) scrollToBottom() }} />)}
                  </div>}
                  {message.content && <MarkdownContent content={message.content} mentions={mentionNames} />}
                </div>
                {message.content && !message.pending && <div className="chat-footer message-tools flex items-center gap-1.5 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity"><time className="text-[11px] text-base-content/45">{formatTime(message.createdAt)}</time></div>}
              </div>
            </div>
          })}

        </div> : <div className="flex h-full min-h-[280px] items-center justify-center px-6 py-10 text-center">
          <div className="max-w-md">
            <div className="mx-auto grid size-14 place-items-center rounded-[20px] bg-primary/10 text-primary"><BotAvatar bot={{ color: (group.members[0]?.color ?? 'slate') as BotColor, icon: (group.members[0]?.icon ?? 'qq-animal-01') as BotIcon }} size="lg" /></div>
            <h2 className="mt-5 text-2xl font-semibold">{group.name}</h2>
            <p className="mt-2 text-sm leading-relaxed text-base-content/60">{group.description || t('在群聊中 @ 某个 Bot，或直接发消息由主持 Bot 协调成员协作。')}</p>
            <div className="mt-5 flex flex-wrap justify-center gap-2">
              {group.members.map((member) => <span key={member.botId} className="inline-flex items-center gap-1.5 rounded-full border border-base-300 bg-base-100 px-2.5 py-1 text-xs text-base-content/70"><BotAvatar bot={member} size="sm" />{member.name}</span>)}
            </div>
          </div>
        </div>}
      </div>
    </div>
  )
}
