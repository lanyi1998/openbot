import { t } from './lib/i18n'
import { CheckCircle2, Menu, PanelRightOpen, Plus, Settings2, Share2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import BotAvatar, { getBotPalette } from './components/BotAvatar'
import Composer from './components/Composer'
import Conversation from './components/Conversation'
import { BotEditor } from './components/Dialogs'
import Login from './components/Login'
import Sidebar from './components/Sidebar'
import BotPanel from './components/BotPanel'
import GroupAvatar from './components/GroupAvatar'
import GroupConversation from './components/GroupConversation'
import GroupEditor from './components/GroupEditor'
import GroupPanel from './components/GroupPanel'
import ProfileDialog from './components/ProfileDialog'
import ShareLinkDialog from './components/ShareLinkDialog'
import { useChatStore } from './store/chatStore'
import { sessionKey } from './lib/api'

type DialogState = 'create' | 'edit' | 'profile' | 'share' | 'group-create' | 'group-edit' | null

export default function App() {
  const { session, bots, messages, activeBotId, generating, streamSegments, pendingRuns, streamRuns, hasOlder, loaded, connectionError, login, refresh, createBot, updateBot, deleteBot, sendMessage, resendMessage, stopGenerating, loadOlder, groups, groupMessages, activeGroupId, groupGenerating, groupLiveTurns, createGroup, updateGroup, deleteGroup, sendGroupMessage, stopGroupGenerating } = useChatStore()
  const bot = bots.find(({ id }) => id === activeBotId) ?? bots[0]
  const activeGroup = groups.find(({ id }) => id === activeGroupId)
  const groupColor = activeGroup?.members.find((member) => member.botId === activeGroup.coordinatorBotId)?.color ?? activeGroup?.members[0]?.color ?? 'amber'
  const palette = getBotPalette(activeGroup ? groupColor : bot?.color ?? 'amber')
  const conversation = bot ? messages[bot.id] : undefined
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [panelOpen, setPanelOpen] = useState(false)
  const [groupPanelOpen, setGroupPanelOpen] = useState(false)
  const [dialog, setDialog] = useState<DialogState>(null)
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [draftFiles, setDraftFiles] = useState<Record<string, File[]>>({})
  const [groupDrafts, setGroupDrafts] = useState<Record<string, string>>({})
  const [groupDraftFiles, setGroupDraftFiles] = useState<Record<string, File[]>>({})
  const [notice, setNotice] = useState('')

  useEffect(() => {
    function renewWhenVisible() {
      if (document.visibilityState === 'visible') void useChatStore.getState().renewSession()
    }
    function onStorage(event: StorageEvent) {
      if (event.key === sessionKey || event.key === null) useChatStore.getState().syncSession()
    }
    renewWhenVisible()
    document.addEventListener('visibilitychange', renewWhenVisible)
    window.addEventListener('storage', onStorage)
    return () => {
      document.removeEventListener('visibilitychange', renewWhenVisible)
      window.removeEventListener('storage', onStorage)
    }
  }, [])

  useEffect(() => {
    if (!session) return
    let stopped = false
    let polling = false
    let timer: number | undefined
    async function poll() {
      if (polling || stopped) return
      polling = true
      if (document.visibilityState === 'visible') await refresh()
      polling = false
      if (!stopped) {
        const state = useChatStore.getState()
        const busy = Object.values(state.generating).some(Boolean) || Object.values(state.groupGenerating).some(Boolean)
        timer = window.setTimeout(() => void poll(), busy ? 10000 : 30000)
      }
    }
    function onVisible() {
      if (document.visibilityState === 'visible') {
        window.clearTimeout(timer)
        void poll()
      }
    }
    void poll()
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      stopped = true
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [session, refresh])

  useEffect(() => {
    if (!session) {
      setDialog(null)
      setDrafts({})
      setDraftFiles({})
      setGroupDrafts({})
      setGroupDraftFiles({})
      setNotice('')
      setSidebarOpen(false)
      setPanelOpen(false)
      setGroupPanelOpen(false)
    }
  }, [session])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 2600)
    return () => window.clearTimeout(timer)
  }, [notice])

  if (!session) return <Login onLogin={login} />

  const setDraft = (text: string) => {
    if (bot) setDrafts((current) => ({ ...current, [bot.id]: text }))
  }
  const setGroupDraft = (id: string, text: string) => setGroupDrafts((current) => ({ ...current, [id]: text }))
  const closeDialog = () => setDialog(null)
  const create = () => { setDialog('create'); setSidebarOpen(false) }
  const reportError = (error: unknown) => setNotice(error instanceof Error ? error.message : t('操作失败，请重试'))

  return (
    <div className="app-shell flex h-dvh w-full overflow-hidden bg-base-100 text-base-content">
      <Sidebar open={sidebarOpen} onClose={() => setSidebarOpen(false)} onCreate={create} onCreateGroup={() => { setDialog('group-create'); setSidebarOpen(false) }} onWorkspace={() => setDialog('profile')} />
      <main className="main-panel relative flex min-w-0 flex-1 flex-col" style={{ '--bot-accent': palette.accent, '--bot-color': palette.background } as CSSProperties}>
        {activeGroup ? <>
          <header className="chat-header-bar grid items-start gap-2">
            <div className="flex min-w-0 items-center">
              <button className="btn btn-circle header-action md:hidden" onClick={() => setSidebarOpen(true)} aria-label={t("打开会话列表")} title={t("打开会话列表")}><Menu size={21} /></button>
            </div>
            <button className="bot-title-pill flex min-w-0 items-center gap-2 rounded-full text-left" title={activeGroup.description || t("{0} 信息", activeGroup.name)} aria-label={t("{0} 信息", activeGroup.name)} onClick={() => setGroupPanelOpen(true)}>
              <GroupAvatar group={activeGroup} size="sm" />
              <span className="min-w-0 truncate font-semibold text-[14px]">{activeGroup.name}</span>
            </button>
            <div className="flex justify-end items-center gap-1">
              <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={() => setDialog('group-edit')} title={t("群聊设置")} aria-label={t("群聊设置")}><Settings2 size={18} /></button>
              <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={() => setGroupPanelOpen(true)} title={t("展开群聊信息")} aria-label={t("展开群聊信息")}><PanelRightOpen size={18} /></button>
              <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={() => setDialog('share')} title={t("分享群聊")} aria-label={t("分享群聊")}><Share2 size={17} /></button>
            </div>
          </header>
          <GroupConversation key={`group-conversation-${activeGroup.id}`} group={activeGroup} bots={bots} messages={groupMessages[activeGroup.id] ?? []} liveTurns={groupLiveTurns[activeGroup.id] ?? []} generating={!!groupGenerating[activeGroup.id]} onNotify={setNotice} />
          <Composer key={`group-composer-${activeGroup.id}`} bot={{ id: activeGroup.id, name: activeGroup.name, description: activeGroup.description, color: 'amber', icon: 'qq-animal-01', createdAt: 0 }} mentions={activeGroup.members} generating={!!groupGenerating[activeGroup.id]} draft={groupDrafts[activeGroup.id] ?? ''} onDraftChange={(text) => setGroupDraft(activeGroup.id, text)} files={groupDraftFiles[activeGroup.id] ?? []} onFilesChange={(files) => setGroupDraftFiles((current) => ({ ...current, [activeGroup.id]: files }))} onSend={async (content, attachments) => {
            setGroupDrafts((current) => current[activeGroup.id] === content ? { ...current, [activeGroup.id]: '' } : current)
            setGroupDraftFiles((current) => ({ ...current, [activeGroup.id]: (current[activeGroup.id] ?? []).filter((file) => !attachments.includes(file)) }))
            try {
              const sent = await sendGroupMessage(activeGroup.id, content, attachments)
              if (!sent) {
                setGroupDrafts((current) => current[activeGroup.id] ? current : { ...current, [activeGroup.id]: content })
                setGroupDraftFiles((current) => ({ ...current, [activeGroup.id]: [...attachments, ...(current[activeGroup.id] ?? [])] }))
              }
              return sent
            } catch (error) {
              reportError(error)
              setGroupDrafts((current) => current[activeGroup.id] ? current : { ...current, [activeGroup.id]: content })
              setGroupDraftFiles((current) => ({ ...current, [activeGroup.id]: [...attachments, ...(current[activeGroup.id] ?? [])] }))
              return false
            }
          }} onStop={() => void stopGroupGenerating(activeGroup.id).catch(reportError)} onNotify={setNotice} />
        </> : bot ? <>
          <header className="chat-header-bar grid items-start gap-2">
            <div className="flex min-w-0 items-center">
              <button className="btn btn-circle header-action md:hidden" onClick={() => setSidebarOpen(true)} aria-label={t("打开会话列表")} title={t("打开会话列表")}><Menu size={21} /></button>
            </div>
            <button className="bot-title-pill flex min-w-0 items-center gap-2 rounded-full text-left" title={bot.description || t("{0} 信息", bot.name)} aria-label={t("{0} 信息", bot.name)} onClick={() => setPanelOpen(true)}>
              <BotAvatar bot={bot} size="sm" />
              <span className="min-w-0 truncate font-semibold text-[14px]">{bot.name}</span>
            </button>
            <div className="flex justify-end items-center gap-1">
              <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={() => setDialog('edit')} title={t("Bot 设置")} aria-label={t("Bot 设置")}><Settings2 size={18} /></button>
              <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={() => setPanelOpen(true)} title={t("展开 Bot 信息")} aria-label={t("展开 Bot 信息")}><PanelRightOpen size={18} /></button>
              <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={() => setDialog('share')} title={t("分享对话")} aria-label={t("分享对话")}><Share2 size={17} /></button>
            </div>
          </header>
          {conversation ? <Conversation key={`conversation-${bot.id}`} bot={bot} messages={conversation} streamSegments={streamSegments[bot.id] ?? []} pendingRunId={pendingRuns[bot.id]} streamRunId={streamRuns[bot.id]} generating={!!generating[bot.id]} hasOlder={!!hasOlder[bot.id]} onLoadOlder={() => loadOlder(bot.id)} onResend={(messageId, content) => resendMessage(bot.id, messageId, content)} onNotify={setNotice} onPrompt={async (prompt) => { try { await sendMessage(bot.id, prompt, []) } catch (error) { reportError(error) } }} /> : <div className="min-h-0 flex-1" aria-busy="true" />}
          <Composer key={`composer-${bot.id}`} bot={bot} generating={!!generating[bot.id]} draft={drafts[bot.id] ?? ''} onDraftChange={setDraft}
            files={draftFiles[bot.id] ?? []}
            onFilesChange={(files) => setDraftFiles((current) => ({ ...current, [bot.id]: files }))}
            onSend={async (content, attachments) => {
              setDrafts((current) => current[bot.id] === content ? { ...current, [bot.id]: '' } : current)
              setDraftFiles((current) => ({ ...current, [bot.id]: (current[bot.id] ?? []).filter((file) => !attachments.includes(file)) }))
              try {
                const sent = await sendMessage(bot.id, content, attachments)
                if (!sent) {
                  setDrafts((current) => current[bot.id] ? current : { ...current, [bot.id]: content })
                  setDraftFiles((current) => ({ ...current, [bot.id]: [...attachments, ...(current[bot.id] ?? [])] }))
                }
                return sent
              }
              catch (error) {
                reportError(error)
                setDrafts((current) => current[bot.id] ? current : { ...current, [bot.id]: content })
                setDraftFiles((current) => ({ ...current, [bot.id]: [...attachments, ...(current[bot.id] ?? [])] }))
                return false
              }
            }}
            onStop={() => void stopGenerating(bot.id).catch(reportError)}
            onNotify={setNotice} />
        </> : <>
          <header className="p-3 md:hidden"><button className="btn btn-circle header-action" onClick={() => setSidebarOpen(true)} aria-label={t("打开会话列表")}><Menu size={21} /></button></header>
          <div className="flex flex-1 items-center justify-center p-6 text-center">
            <div>
              <div className="grid size-14 place-items-center rounded-[20px] bg-primary text-primary-content font-semibold text-2xl mx-auto mb-5">O</div>
              <h2 className="text-2xl font-semibold mb-2">{loaded ? t('创建你的第一个 Bot') : t('正在加载工作区…')}</h2>
              {loaded && <p className="text-sm text-base-content/60 mb-5">{t("给它一个名字和职责，即可开始对话。")}</p>}
              {loaded && <button className="btn btn-primary rounded-xl" onClick={create}><Plus size={18} />{t("新建 Bot")}</button>}
            </div>
          </div>
        </>}
        {connectionError && <div role="status" className="absolute top-16 right-4 z-20 rounded-xl border border-base-300 bg-base-100 px-4 py-2 shadow-sm text-sm text-base-content/70">{connectionError}</div>}
      </main>
      {panelOpen && bot && !activeGroup && <BotPanel key={bot.id} bot={bot} onClose={() => setPanelOpen(false)} onSettings={() => { setPanelOpen(false); setDialog('edit') }} />}
      {groupPanelOpen && activeGroup && <GroupPanel key={activeGroup.id} group={activeGroup} onClose={() => setGroupPanelOpen(false)} />}
      {dialog === 'group-create' && <GroupEditor bots={bots} onClose={closeDialog} onSave={async (form) => { await createGroup(form); setNotice(t('群聊已创建')) }} />}
      {dialog === 'group-edit' && activeGroup && <GroupEditor group={activeGroup} bots={bots} onClose={closeDialog} onSave={async (form) => { await updateGroup(activeGroup.id, form); setNotice(t('群聊设置已保存')) }} onDelete={async () => { await deleteGroup(activeGroup.id); setGroupDrafts((current) => { const next = { ...current }; delete next[activeGroup.id]; return next }); setGroupDraftFiles((current) => { const next = { ...current }; delete next[activeGroup.id]; return next }); closeDialog(); setNotice(t('群聊已删除')) }} />}
      {dialog === 'create' && <BotEditor onClose={closeDialog} onSave={async (form) => { const id = await createBot(form); setNotice(t('Bot 已创建')); return id }} />}
      {dialog === 'edit' && bot && <BotEditor bot={bot} onClose={closeDialog} onSave={async (form) => { await updateBot(bot.id, form); setNotice(t('Bot 设置已保存')); return bot.id }} onDelete={async () => { await deleteBot(bot.id); setDraftFiles((current) => { const next = { ...current }; delete next[bot.id]; return next }); closeDialog(); setNotice(t('Bot 已删除')) }} />}
      {dialog === 'profile' && <ProfileDialog onClose={closeDialog} onNotify={setNotice} />}
      {dialog === 'share' && (activeGroup || bot) && <ShareLinkDialog key={`${activeGroup ? 'group' : 'bot'}-${activeGroup?.id ?? bot?.id}`} targetType={activeGroup ? 'group' : 'bot'} targetId={activeGroup?.id ?? bot?.id ?? ''} onClose={closeDialog} onNotify={setNotice} />}
      {notice && <div role="status" className="fixed bottom-24 left-1/2 z-50 flex -translate-x-1/2 items-center gap-2.5 rounded-xl border border-base-300 bg-base-100 p-3 shadow-lg text-sm max-w-[90vw] sm:bottom-28"><CheckCircle2 size={18} className="shrink-0 text-primary" /><span>{notice}</span><button className="btn btn-ghost btn-xs btn-circle" onClick={() => setNotice('')} aria-label={t("关闭提示")}><X size={14} /></button></div>}
    </div>
  )
}
