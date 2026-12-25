import { t } from '../lib/i18n'
import { ArrowUp, FileText, Plus, Square, X } from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { Bot, GroupMember } from '../lib/types'
import BotAvatar from './BotAvatar'
import { formatFileSize } from '../lib/format'

const maxFiles = 8
const maxFileSize = 25 * 1024 * 1024
const maxTotalSize = 64 * 1024 * 1024

interface ComposerProps {
  bot: Bot
  generating: boolean
  allowFiles?: boolean
  draft: string
  files: File[]
  onDraftChange: (draft: string) => void
  onFilesChange: (files: File[]) => void
  onSend: (content: string, files: File[]) => Promise<boolean>
  onStop: () => void
  onNotify: (message: string) => void
  mentions?: Pick<GroupMember, 'name' | 'color' | 'icon'>[]
}

export default function Composer({ bot, generating, allowFiles = true, draft, files, onDraftChange, onFilesChange, onSend, onStop, onNotify, mentions = [] }: ComposerProps) {
  const [sending, setSending] = useState(false)
  const [mention, setMention] = useState<{ start: number; query: string } | null>(null)
  const [activeIndex, setActiveIndex] = useState(0)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const mentionMenuRef = useRef<HTMLUListElement>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const canSend = !!(draft.trim() || files.length) && !sending
  const mentionItems = useMemo(() => {
    if (!mention) return []
    const query = mention.query.toLowerCase()
    return mentions.filter((member) => member.name.toLowerCase().includes(query))
  }, [mention, mentions])

  useEffect(() => {
    setActiveIndex(0)
  }, [mention?.start, mention?.query, mentionItems.length])

  useEffect(() => {
    const menu = mentionMenuRef.current
    if (!menu) return
    const item = menu.children[activeIndex] as HTMLElement | undefined
    if (!item) return
    const menuRect = menu.getBoundingClientRect()
    const itemRect = item.getBoundingClientRect()
    if (itemRect.top < menuRect.top) menu.scrollTop -= menuRect.top - itemRect.top
    else if (itemRect.bottom > menuRect.bottom) menu.scrollTop += itemRect.bottom - menuRect.bottom
  }, [activeIndex, mention])

  function detectMentionFrom(value: string, caret: number) {
    if (!mentions.length) { setMention(null); return }
    const before = value.slice(0, caret)
    const match = before.match(/(?:^|[\s(])@([^\s@]{0,64})$/)
    if (!match) { setMention(null); return }
    const start = caret - match[1].length - 1
    setMention({ start, query: match[1] })
  }

  function detectMention() {
    const input = inputRef.current
    if (!input) return
    detectMentionFrom(draft, input.selectionStart ?? draft.length)
  }

  function insertMention(name: string) {
    if (!mention) return
    const input = inputRef.current
    const caret = input?.selectionStart ?? draft.length
    const next = `${draft.slice(0, mention.start)}@${name} ${draft.slice(caret)}`
    onDraftChange(next)
    setMention(null)
    const pos = mention.start + name.length + 2
    window.requestAnimationFrame(() => {
      const element = inputRef.current
      if (element) {
        element.focus()
        element.setSelectionRange(pos, pos)
      }
    })
  }

  useLayoutEffect(() => {
    const input = inputRef.current
    if (input) {
      input.style.height = 'auto'
      input.style.height = `${Math.min(input.scrollHeight, 150)}px`
    }
  }, [draft, bot.id])

  function addFiles(selected: File[]) {
    if (!allowFiles || sending || !selected.length) return
    const next = [...files, ...selected]
    if (next.length > maxFiles) { onNotify(t('每条消息最多发送 8 个附件')); return }
    if (selected.some((file) => file.size > maxFileSize)) { onNotify(t('单个附件不能超过 25 MB')); return }
    if (next.reduce((sum, file) => sum + file.size, 0) > maxTotalSize) { onNotify(t('单条消息附件总大小不能超过 64 MB')); return }
    if (selected.some((file) => /^\.env(?:\.|$)/i.test(file.name))) { onNotify(t('不能上传环境变量文件')); return }
    onFilesChange(next)
    inputRef.current?.focus()
  }

  async function send() {
    if (!canSend) return
    setMention(null)
    setSending(true)
    try {
      await onSend(draft, files)
    } finally {
      setSending(false)
      inputRef.current?.focus()
    }
  }

  return (
    <div className="composer-area">
      <form className="composer" onSubmit={(event) => { event.preventDefault(); void send() }} onDragOver={(event) => {
        if (event.dataTransfer.types.includes('Files')) event.preventDefault()
      }} onDrop={(event) => {
        if (event.dataTransfer.files.length) { event.preventDefault(); addFiles(Array.from(event.dataTransfer.files)) }
      }}>
        {allowFiles && files.length > 0 && <div className="flex gap-2 flex-wrap px-3 pt-3 pb-1">
          {files.map((file, index) => (
            <div className="composer-attachment" key={`${file.name}-${file.lastModified}-${index}`}>
              <FileText size={16} className="shrink-0 text-primary" />
              <span className="min-w-0 flex-1"><span className="block truncate max-w-[155px] text-xs">{file.name}</span><span className="block text-[11px] text-base-content/55">{formatFileSize(file.size)}</span></span>
              <button className="btn btn-ghost btn-circle btn-xs shrink-0" type="button" disabled={sending} aria-label={t("移除 {0}", file.name)} onClick={() => onFilesChange(files.filter((_, i) => i !== index))}><X size={13} /></button>
            </div>
          ))}
        </div>}
        {mention && mentionItems.length > 0 && <ul ref={mentionMenuRef} className="mention-menu" role="listbox" aria-label={t("可提及的成员")}>
          {mentionItems.map((member, index) => (
            <li key={member.name} role="option" aria-selected={index === activeIndex}>
              <button type="button" className={`mention-item ${index === activeIndex ? 'mention-item-active' : ''}`} onMouseDown={(event) => { event.preventDefault(); insertMention(member.name) }} onMouseEnter={() => setActiveIndex(index)}>
                <BotAvatar bot={member} size="sm" />
                <span className="truncate">{member.name}</span>
              </button>
            </li>
          ))}
        </ul>}
        <div className="composer-row flex items-end gap-2">
          {allowFiles && <>
            <input type="file" ref={fileRef} className="hidden" multiple aria-label={t("选择文件和图片")} onChange={(event) => {
              addFiles(Array.from(event.target.files ?? []))
              event.target.value = ''
            }} />
            <button type="button" disabled={sending} className="btn btn-ghost btn-circle composer-control composer-secondary" onClick={() => fileRef.current?.click()} title={t("添加附件")} aria-label={t("添加附件")}><Plus size={20} strokeWidth={2.1} /></button>
          </>}
          <textarea className="textarea textarea-ghost composer-input flex-1 resize-none shadow-none focus:outline-none" ref={inputRef} rows={1} placeholder={t("给 {0} 发消息", bot.name)} aria-label={t("给 {0} 发消息", bot.name)} title={t("Enter 发送，Shift + Enter 换行")} value={draft} onChange={(event) => { onDraftChange(event.target.value); detectMentionFrom(event.target.value, event.target.selectionStart ?? event.target.value.length) }} onSelect={() => detectMention()} onBlur={() => setMention(null)} onPaste={(event) => {
            const pasted = Array.from(event.clipboardData.files)
            if (pasted.length) { event.preventDefault(); addFiles(pasted) }
          }} onKeyDown={(event) => {
            if (mention && mentionItems.length) {
              if (event.key === 'ArrowDown') { event.preventDefault(); setActiveIndex((index) => (index + 1) % mentionItems.length); return }
              if (event.key === 'ArrowUp') { event.preventDefault(); setActiveIndex((index) => (index - 1 + mentionItems.length) % mentionItems.length); return }
              if (event.key === 'Enter' || event.key === 'Tab') { event.preventDefault(); insertMention(mentionItems[Math.min(activeIndex, mentionItems.length - 1)].name); return }
              if (event.key === 'Escape') { event.preventDefault(); setMention(null); return }
            }
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
              event.preventDefault()
              void send()
            }
          }} />
          <div className="flex shrink-0 items-center gap-2">
            <button type="submit" disabled={!canSend} className="btn btn-circle composer-control composer-accent" title={generating ? t('发送消息（插入当前任务）') : t('发送消息')} aria-label={t("发送消息")}>{sending ? <span className="loading loading-spinner loading-xs" /> : <ArrowUp size={20} strokeWidth={2.3} />}</button>
            {generating && <button type="button" className="btn btn-circle composer-control composer-accent" onClick={onStop} title={t("停止回复")} aria-label={t("停止回复")}><Square size={14} fill="currentColor" /></button>}
          </div>
        </div>
      </form>
    </div>
  )
}
