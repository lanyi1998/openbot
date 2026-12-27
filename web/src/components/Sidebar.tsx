import { t } from '../lib/i18n'
import { Plus, Search, Settings2, UsersRound, X } from 'lucide-react'
import { type HTMLAttributes, useEffect, useRef, useState } from 'react'
import { useChatStore } from '../store/chatStore'
import { messagePreview } from '../lib/format'
import BotAvatar from './BotAvatar'
import GroupAvatar from './GroupAvatar'
import LanguageToggle from './LanguageToggle'

interface SidebarProps {
  open: boolean
  onClose: () => void
  onCreate: () => void
  onCreateGroup: () => void
  onWorkspace: () => void
}

export default function Sidebar({ open, onClose, onCreate, onCreateGroup, onWorkspace }: SidebarProps) {
  const { session, profile, bots, messages, activeBotId, generating, selectBot, groups, groupMessages, activeGroupId, groupGenerating, selectGroup, refresh } = useChatStore()
  const pullToRefresh = usePullToRefresh(refresh)
  const displayName = profile?.name?.trim() || session?.login || t('我的工作区')
  const initials = (displayName.replace(/\s+/g, '').slice(0, 2) || 'OB').toUpperCase()
  const [query, setQuery] = useState('')
  const [searchOpen, setSearchOpen] = useState(false)
  const searchRef = useRef<HTMLInputElement>(null)
  const searchTerm = query.trim().toLowerCase()
  const recentMessage = (bot: (typeof bots)[number]) => {
    const local = messages[bot.id]?.at(-1)
    const remote = bot.lastMessage
    return remote && (!local || remote.createdAt > local.createdAt) ? remote : local
  }
  const filtered = bots
    .filter((bot) => `${bot.name} ${bot.description} ${messagePreview(recentMessage(bot))}`.toLowerCase().includes(searchTerm))
    .sort((a, b) => (recentMessage(b)?.createdAt ?? b.createdAt) - (recentMessage(a)?.createdAt ?? a.createdAt))
  const groupPreview = (group: (typeof groups)[number]) => {
    const local = groupMessages[group.id]?.at(-1)
    const remote = group.lastMessage
    const latest = remote && (!local || remote.createdAt > local.createdAt) ? remote : local
    if (!latest) return t('开始群聊')
    return latest.content.replace(/[*`#]/g, '').replace(/\s+/g, ' ').trim() || t('新消息')
  }
  const filteredGroups = groups
    .filter((group) => `${group.name} ${group.description} ${groupPreview(group)}`.toLowerCase().includes(searchTerm))
    .sort((a, b) => {
      const aTime = groupMessages[a.id]?.at(-1)?.createdAt ?? a.lastMessage?.createdAt ?? a.updatedAt
      const bTime = groupMessages[b.id]?.at(-1)?.createdAt ?? b.lastMessage?.createdAt ?? b.updatedAt
      return bTime - aTime
    })

  useEffect(() => {
    if (searchOpen) searchRef.current?.focus()
  }, [searchOpen])

  function toggleSearch() {
    if (searchOpen) setQuery('')
    setSearchOpen(!searchOpen)
  }

  return (
    <>
      {open && <button className="fixed inset-0 z-30 bg-black/25 md:hidden" onClick={onClose} aria-label={t("关闭会话列表")} />}
      <aside className={`sidebar fixed inset-y-0 left-0 z-40 flex w-[280px] flex-col md:static md:z-auto ${open ? 'visible translate-x-0' : 'invisible -translate-x-full md:visible md:translate-x-0'}`}>
        <div className="sidebar-top">
          <div className="flex items-center justify-between gap-2 md:justify-end">
            <button className="btn btn-circle sidebar-action md:hidden" title={t("关闭会话列表")} aria-label={t("关闭会话列表")} onClick={onClose}><X size={20} /></button>
            <div className="flex shrink-0 items-center gap-2.5">
              <button className="btn btn-circle sidebar-action" title={t("搜索会话")} aria-label={t("搜索会话")} aria-expanded={searchOpen} onClick={toggleSearch}>{searchOpen ? <X size={18} /> : <Search size={18} strokeWidth={1.8} />}</button>
              <button className="btn btn-circle sidebar-action" title={t("新建群聊")} aria-label={t("新建群聊")} onClick={onCreateGroup}><UsersRound size={18} strokeWidth={1.8} /></button>
              <button className="btn btn-circle sidebar-action" title={t("新建 Bot")} aria-label={t("新建 Bot")} onClick={onCreate}><Plus size={20} strokeWidth={1.7} /></button>
            </div>
          </div>
          {searchOpen && <label className="input sidebar-search mt-4 w-full h-10 bg-base-100 rounded-full border-base-300 shadow-none">
            <Search size={16} className="shrink-0 text-base-content/45" />
            <input ref={searchRef} type="search" placeholder={t("搜索 Bot 或会话")} value={query} onChange={(event) => setQuery(event.target.value)} onKeyDown={(event) => { if (event.key === 'Escape') toggleSearch() }} aria-label={t("搜索 Bot 或会话")} />
            {query && <button type="button" className="btn btn-ghost btn-xs btn-circle" onClick={() => setQuery('')} aria-label={t("清空搜索")}><X size={14} /></button>}
          </label>}
        </div>
        <nav {...pullToRefresh} className="sidebar-list relative min-h-0 flex-1 select-none overflow-y-auto overscroll-y-contain" aria-label={t("会话")}>
          {pullToRefresh['aria-busy'] && <span className="loading loading-spinner loading-xs absolute top-0 left-1/2 -translate-x-1/2 pointer-events-none" />}
          {!!filteredGroups.length && <p className="px-3 pb-1 pt-2 text-xs font-medium text-base-content/45">{t("群聊")}</p>}
          {filteredGroups.map((group) => {
            const active = group.id === activeGroupId
            return (
              <button key={group.id} type="button" onClick={() => { selectGroup(group.id); onClose() }} aria-current={active ? 'page' : undefined} className={`bot-row relative flex w-full items-center text-left ${active ? 'bot-row-active' : 'hover:bg-base-300/60'}`}>
                <GroupAvatar group={group} />
                <span className="min-w-0 flex-1">
                  <span className="bot-name block truncate">{group.name}</span>
                  <span className={`bot-preview block truncate ${groupGenerating[group.id] ? 'text-primary' : ''}`}>{groupGenerating[group.id] ? t('正在协作…') : groupPreview(group)}</span>
                </span>
              </button>
            )
          })}
          {!!filteredGroups.length && !!filtered.length && <p className="px-3 pb-1 pt-3 text-xs font-medium text-base-content/45">Bot</p>}
          {filtered.map((bot) => {
            const recent = recentMessage(bot)
            const active = !activeGroupId && bot.id === activeBotId
            return (
              <button key={bot.id} type="button" onClick={() => { selectBot(bot.id); onClose() }} aria-current={active ? 'page' : undefined} className={`bot-row relative flex w-full items-center text-left ${active ? 'bot-row-active' : 'hover:bg-base-300/60'}`}>
                <BotAvatar bot={bot} />
                <span className="min-w-0 flex-1">
                  <span className="bot-name block truncate">{bot.name}</span>
                  <span className={`bot-preview block truncate ${generating[bot.id] ? 'text-primary' : ''}`}>{generating[bot.id] ? t('正在回复…') : messagePreview(recent)}</span>
                </span>
              </button>
            )
          })}
          {!filtered.length && !filteredGroups.length && <p className="px-3 py-8 text-center text-sm text-base-content/55">{t("没有找到相关会话")}</p>}
        </nav>
        <div className="sidebar-footer">
          <div className="flex items-center justify-between gap-2">
            <button className="workspace-profile flex min-w-0 flex-1 items-center gap-2 rounded-full text-left" onClick={onWorkspace} aria-label={t("个人设置")}>
              <span className="avatar avatar-placeholder shrink-0"><span className="workspace-avatar grid place-items-center rounded-full text-[13px] font-medium">{initials}</span></span>
              <span className="min-w-0 truncate text-[14px] font-medium">{displayName}</span>
            </button>
            <LanguageToggle sidebar />
            <button className="btn btn-circle sidebar-action shrink-0" onClick={onWorkspace} title={t("个人设置")} aria-label={t("打开个人设置")}><Settings2 size={18} strokeWidth={1.9} /></button>
          </div>
        </div>
      </aside>
    </>
  )
}

function usePullToRefresh(refresh: () => Promise<void>) {
  const [refreshing, setRefreshing] = useState(false)
  const busy = useRef(false)
  const start = useRef<{ clientX: number; clientY: number } | null>(null)
  const dragged = useRef(false)
  const lastWheel = useRef(-Infinity)

  async function refreshList() {
    if (busy.current) return
    busy.current = true
    setRefreshing(true)
    try {
      await refresh()
    } finally {
      busy.current = false
      setRefreshing(false)
    }
  }

  function pull(point: { clientX: number; clientY: number }) {
    if (!start.current) return
    const distance = point.clientY - start.current.clientY
    if (distance < -8 || Math.abs(point.clientX - start.current.clientX) > 32) {
      start.current = null
    } else if (distance >= 48) {
      start.current = null
      dragged.current = true
      void refreshList()
    }
  }

  return {
    'aria-busy': refreshing,
    onTouchStart(event) {
      dragged.current = false
      start.current = event.touches.length === 1 && event.currentTarget.scrollTop <= 0 ? event.touches[0] : null
    },
    onTouchMove(event) {
      if (event.touches.length === 1) pull(event.touches[0])
      else start.current = null
    },
    onMouseDown(event) {
      dragged.current = false
      start.current = event.button === 0 && event.currentTarget.scrollTop <= 0 ? event : null
    },
    onMouseMove(event) {
      if (event.buttons === 1) pull(event)
      else start.current = null
    },
    onClickCapture(event) {
      if (dragged.current && event.detail) event.stopPropagation()
    },
    onWheel(event) {
      // 触控板的惯性滚动到顶时，等下一次主动滑动再刷新。
      const first = event.timeStamp - lastWheel.current > 250
      lastWheel.current = event.timeStamp
      if (first && !event.ctrlKey && event.currentTarget.scrollTop <= 0 && -event.deltaY > Math.abs(event.deltaX)) {
        void refreshList()
      }
    },
  } satisfies HTMLAttributes<HTMLElement>
}
