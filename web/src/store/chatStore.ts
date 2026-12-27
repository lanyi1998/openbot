import { clearReplies, notifyReplies, requestReplyPermission, trackReply } from '../lib/replyNotifications'
import { t } from '../lib/i18n'
import { create } from 'zustand'
import { needsRenewal } from '../lib/session'
import { api, ApiError, clearSession, readSession, writeSession } from '../lib/api'
import { clearAttachmentPreviews } from '../lib/attachmentPreview'
import type { Session } from '../lib/api'
import type { Attachment, Bot, BotForm, GroupChat, GroupForm, GroupMessage, LLMInput, LiveGroupTurn, Message, ReplySegment, UserProfile } from '../lib/types'

interface ChatState {
  session: Session | null
  profile: UserProfile | null
  bots: Bot[]
  messages: Record<string, Message[]>
  activeBotId: string
  pendingRuns: Record<string, string | undefined>
  generating: Record<string, boolean>
  streamSegments: Record<string, ReplySegment[]>
  streamRuns: Record<string, string | undefined>
  hasOlder: Record<string, boolean>
  loaded: boolean
  connectionError: string
  login: (login: string, password: string, remember: boolean) => Promise<void>
  logout: () => void
  updateProfile: (name: string, llms: LLMInput[]) => Promise<UserProfile>
  loadProfile: () => Promise<void>
  clearWorkspace: () => Promise<void>
  renewSession: () => Promise<void>
  syncSession: () => void
  refresh: () => Promise<void>
  refreshConversation: (id: string) => Promise<void>
  loadOlder: (id: string) => Promise<void>
  selectBot: (id: string) => void
  createBot: (form: BotForm) => Promise<string>
  updateBot: (id: string, form: BotForm) => Promise<void>
  deleteBot: (id: string) => Promise<void>
  sendMessage: (id: string, content: string, attachments: File[]) => Promise<boolean>
  resendMessage: (id: string, messageId: string, content: string) => Promise<void>
  stopGenerating: (id: string) => Promise<void>
  groups: GroupChat[]
  groupMessages: Record<string, GroupMessage[]>
  activeGroupId: string
  groupPendingRuns: Record<string, string | undefined>
  groupGenerating: Record<string, boolean>
  groupLiveTurns: Record<string, LiveGroupTurn[]>
  groupStreamRuns: Record<string, string | undefined>
  refreshGroupConversation: (id: string) => Promise<void>
  selectGroup: (id: string) => void
  createGroup: (form: GroupForm) => Promise<string>
  updateGroup: (id: string, form: GroupForm) => Promise<void>
  deleteGroup: (id: string) => Promise<void>
  sendGroupMessage: (id: string, content: string, attachments: File[]) => Promise<boolean>
  stopGroupGenerating: (id: string) => Promise<void>
}

const sending = new Set<string>()
const groupSending = new Set<string>()
const localAttachmentUrls = new Map<string, string[]>()
const streams = new Map<string, { runId: string; controller: AbortController }>()
const groupStreams = new Map<string, { runId: string; controller: AbortController }>()
const conversationRequests = new Map<string, number>()
const groupConversationRequests = new Map<string, number>()
let revision = 0
const handoffSeenKey = 'openbot-handoffs-seen'
const handledHandoffs = new Set<string>((() => {
  try { return JSON.parse(sessionStorage.getItem(handoffSeenKey) ?? '[]') as string[] } catch { return [] }
})())
function markHandoffSeen(id: string) {
  handledHandoffs.add(id)
  try { sessionStorage.setItem(handoffSeenKey, JSON.stringify([...handledHandoffs])) } catch { /* ignore storage errors */ }
}
function clearHandoffsSeen() {
  handledHandoffs.clear()
  try { sessionStorage.removeItem(handoffSeenKey) } catch { /* ignore storage errors */ }
}
const empty = {
  profile: null as UserProfile | null,
  bots: [] as Bot[],
  messages: {} as Record<string, Message[]>,
  activeBotId: '',
  pendingRuns: {} as Record<string, string | undefined>,
  generating: {} as Record<string, boolean>,
  streamSegments: {} as Record<string, ReplySegment[]>,
  streamRuns: {} as Record<string, string | undefined>,
  hasOlder: {} as Record<string, boolean>,
  groups: [] as GroupChat[],
  groupMessages: {} as Record<string, GroupMessage[]>,
  activeGroupId: '',
  groupPendingRuns: {} as Record<string, string | undefined>,
  groupGenerating: {} as Record<string, boolean>,
  groupLiveTurns: {} as Record<string, LiveGroupTurn[]>,
  groupStreamRuns: {} as Record<string, string | undefined>,
  loaded: false,
  connectionError: '',
}

export const useChatStore = create<ChatState>()((set, get) => {
  // 续期前已发出的请求和正在接收的流仍属于同一次登录。
  const previousTokens = new Set<string>()
  let renewal: Promise<void> | undefined

  function replaceSession(session: Session) {
    const previous = get().session
    if (!previous || previous.token === session.token) return
    previousTokens.add(previous.token)
    set({ session })
  }

  function current(token: string) {
    return get().session?.token === token || previousTokens.has(token)
  }

  // Only retry reads. The server may have accepted a send before the connection closed.
  async function retryRefresh<T>(token: string, read: () => Promise<T>) {
    const delays = [1000, 2000, 4000]
    for (let attempt = 0; ; attempt++) {
      try {
        return await read()
      } catch (error) {
        if (!(error instanceof ApiError) || (error.status !== 0 && error.status < 500) || attempt >= delays.length) throw error
        await new Promise((resolve) => window.setTimeout(resolve, delays[attempt]))
        if (!current(token)) throw error
      }
    }
  }

  function handleError(error: unknown, token: string) {
    if (get().session?.token === token && error instanceof ApiError && error.status === 401) get().logout()
  }

  function localAttachmentsFor(localId: string, files: File[]): Attachment[] {
    return files.map((file, index) => {
      const url = URL.createObjectURL(file)
      const urls = localAttachmentUrls.get(localId) ?? []
      urls.push(url)
      localAttachmentUrls.set(localId, urls)
      return { id: `${localId}-${index}`, name: file.name, size: file.size, contentType: file.type || 'application/octet-stream', localUrl: url }
    })
  }

  function releaseLocalUrls(messageId: string) {
    const urls = localAttachmentUrls.get(messageId)
    if (!urls) return
    for (const url of urls) URL.revokeObjectURL(url)
    localAttachmentUrls.delete(messageId)
  }

  function releaseAllLocalUrls() {
    for (const messageId of [...localAttachmentUrls.keys()]) releaseLocalUrls(messageId)
  }

  function stopStream(id: string) {
    streams.get(id)?.controller.abort()
    streams.delete(id)
  }

  function stopGroupStream(id: string) {
    groupStreams.get(id)?.controller.abort()
    groupStreams.delete(id)
  }

  function stopAllStreams() {
    clearReplies()
    for (const { controller } of streams.values()) controller.abort()
    streams.clear()
    for (const { controller } of groupStreams.values()) controller.abort()
    groupStreams.clear()
    conversationRequests.clear()
    groupConversationRequests.clear()
  }

  async function watchRun(token: string, id: string, runId: string) {
    stopStream(id)
    const controller = new AbortController()
    const connection = { runId, controller }
    streams.set(id, connection)
    const received: ReplySegment[] = []
    let bufferedSegments: ReplySegment[] | undefined
    let renderFrame: number | undefined
    let previousSegments: ReplySegment[] = []
    function flushSegments() {
      if (renderFrame !== undefined) window.cancelAnimationFrame(renderFrame)
      renderFrame = undefined
      const segments = bufferedSegments
      bufferedSegments = undefined
      if (segments === undefined || !current(token) || streams.get(id) !== connection || get().streamRuns[id] !== runId) return
      set((state) => ({ streamSegments: { ...state.streamSegments, [id]: segments } }))
    }
    if (current(token)) {
      if (get().streamRuns[id] !== runId) {
        previousSegments = []
        set((state) => ({
          streamSegments: { ...state.streamSegments, [id]: [] },
          streamRuns: { ...state.streamRuns, [id]: runId },
        }))
      } else {
        previousSegments = [...(get().streamSegments[id] ?? [])]
      }
    }
    try {
      await api.streamRun(token, id, runId, (event) => {
        if (!current(token) || streams.get(id) !== connection || get().streamRuns[id] !== runId) return
        if (!event.delta) return
        const index = event.segment ?? 0
        const part = received[index]
        received[index] = {
          content: (part?.content ?? '') + event.delta,
          createdAt: event.createdAt ?? part?.createdAt ?? previousSegments[index]?.createdAt ?? Date.now(),
        }
        const next: ReplySegment[] = []
        for (let i = 0; i < Math.max(received.length, previousSegments.length); i++) {
          const text = received[i]
          const old = previousSegments[i]
          if (!text) { if (old) next[i] = old; continue }
          next[i] = old && old.createdAt === text.createdAt && old.content.startsWith(text.content) ? old : text
        }
        bufferedSegments = next
        if (renderFrame === undefined) renderFrame = window.requestAnimationFrame(flushSegments)
      }, controller.signal)
    } catch {
      // Stream interruptions are reconciled by the next conversation refresh.
    } finally {
      flushSegments()
      if (streams.get(id) === connection) {
        streams.delete(id)
        if (current(token)) await get().refreshConversation(id).catch(() => {})
      }
    }
  }

  async function watchGroupRun(token: string, id: string, runId: string) {
    stopGroupStream(id)
    const controller = new AbortController()
    const connection = { runId, controller }
    groupStreams.set(id, connection)
    if (current(token)) {
      set((state) => ({
        groupStreamRuns: { ...state.groupStreamRuns, [id]: runId },
        groupLiveTurns: { ...state.groupLiveTurns, [id]: [] },
      }))
    }
    try {
      await api.streamGroupRun(token, id, runId, (event) => {
        if (!current(token) || groupStreams.get(id) !== connection || get().groupStreamRuns[id] !== runId) return
        set((state) => {
          const turns = [...(state.groupLiveTurns[id] ?? [])]
          if (event.type === 'turn_start' && event.turnId) {
            if (!turns.some((turn) => turn.turnId === event.turnId)) {
              turns.push({ turnId: event.turnId, botId: event.botId ?? '', botName: event.botName ?? 'Bot', kind: event.kind, content: '', done: false })
            }
          } else if (event.type === 'turn_delta' && event.turnId) {
            const index = turns.findIndex((turn) => turn.turnId === event.turnId)
            if (index >= 0) turns[index] = { ...turns[index], content: turns[index].content + (event.delta ?? '') }
          } else if (event.type === 'turn_end' && event.turnId) {
            const index = turns.findIndex((turn) => turn.turnId === event.turnId)
            if (index >= 0) turns[index] = { ...turns[index], done: true, status: event.status, error: event.error, messageId: event.messageId }
          }
          return { groupLiveTurns: { ...state.groupLiveTurns, [id]: turns } }
        })
      }, controller.signal)
    } catch {
      // Stream interruptions are reconciled by the next conversation refresh.
    } finally {
      if (groupStreams.get(id) === connection) {
        groupStreams.delete(id)
        if (current(token)) await get().refreshGroupConversation(id).catch(() => {})
      }
    }
  }

  function sessionToken() {
    const token = get().session?.token
    if (!token) throw new ApiError(401, t('请先登录'))
    return token
  }

  async function tokenForSend(token: string) {
    await get().renewSession()
    if (!current(token)) throw new ApiError(401, t('请先登录'))
    return sessionToken()
  }

  async function action<T>(callback: (token: string) => Promise<T>): Promise<T> {
    const token = sessionToken()
    try {
      return await callback(token)
    } catch (error) {
      handleError(error, token)
      throw error
    }
  }

  return {
    ...empty,
    session: readSession(),

    login: async (login, password, remember) => {
      const session = await api.login(login, password, remember)
      revision++
      sending.clear()
      groupSending.clear()
      stopAllStreams()
      releaseAllLocalUrls()
      clearAttachmentPreviews()
      clearHandoffsSeen()
      previousTokens.clear()
      renewal = undefined
      writeSession(session)
      clearSession(!remember)
      set({ ...empty, session })
      await get().refresh()
    },

    updateProfile: (name, llms) => action(async (token) => {
      const profile = await api.saveProfile(token, name, llms)
      if (current(token)) set({ profile })
      return profile
    }),

    loadProfile: () => action(async (token) => {
      const profile = await api.profile(token)
      if (current(token)) set({ profile })
    }),

    clearWorkspace: () => action(async (token) => {
      await api.clearWorkspace(token)
      if (!current(token)) return
      revision++
      sending.clear()
      groupSending.clear()
      stopAllStreams()
      releaseAllLocalUrls()
      clearAttachmentPreviews()
      set((state) => ({
        bots: [],
        messages: {},
        activeBotId: '',
        pendingRuns: {},
        generating: {},
        streamSegments: {},
        streamRuns: {},
        hasOlder: {},
        groups: [],
        groupMessages: {},
        activeGroupId: '',
        groupPendingRuns: {},
        groupGenerating: {},
        groupLiveTurns: {},
        groupStreamRuns: {},
        profile: state.profile,
      }))
      await get().refresh()
    }),

    logout: () => {
      revision++
      sending.clear()
      groupSending.clear()
      stopAllStreams()
      releaseAllLocalUrls()
      clearAttachmentPreviews()
      clearHandoffsSeen()
      previousTokens.clear()
      renewal = undefined
      const session = get().session
      if (session && readSession()?.token === session.token) clearSession(session.remember)
      set({ ...empty, session: null })
    },

    syncSession: () => {
      const session = get().session
      if (!session?.remember) return
      const saved = readSession()
      if (saved?.login === session.login) replaceSession(saved)
      else get().logout()
    },

    renewSession: async () => {
      const session = get().session
      if (!session || !needsRenewal(session.token)) return
      if (renewal) return renewal
      const pending = api.renewSession(session.token).then(({ token }) => {
        if (!token || get().session !== session || readSession()?.token !== session.token) return
        const updated = { ...session, token }
        writeSession(updated)
        replaceSession(updated)
      }).catch((error) => {
        // 临时网络错误不影响原凭证的使用。
        handleError(error, session.token)
      }).finally(() => {
        if (renewal === pending) renewal = undefined
      })
      renewal = pending
      return pending
    },

    refresh: async () => {
      const token = get().session?.token
      if (!token) return
      const started = revision
      try {
        const existingProfile = get().profile
        const [bots, groups, profile] = await retryRefresh(token, () => Promise.all([
          api.listBots(token),
          api.groups(token),
          existingProfile ? Promise.resolve(existingProfile) : api.profile(token),
        ]))
        if (!current(token) || started !== revision) return
        set((state) => {
          const activeBotId = bots.some(({ id }) => id === state.activeBotId) ? state.activeBotId : bots[0]?.id ?? ''
          const pendingRuns = Object.fromEntries(bots.map((bot) => [bot.id, bot.pendingRun?.id]))
          const generating = Object.fromEntries(bots.map((bot) => [bot.id, !!bot.pendingRun || sending.has(bot.id)]))
          const activeGroupId = groups.some(({ id }) => id === state.activeGroupId) ? state.activeGroupId : ''
          const groupPendingRuns = Object.fromEntries(groups.map((group) => [group.id, group.pendingRun?.id]))
          const groupGenerating = Object.fromEntries(groups.map((group) => [group.id, !!group.pendingRun || groupSending.has(group.id)]))
          return { profile, bots, groups, activeBotId, pendingRuns, generating, activeGroupId, groupPendingRuns, groupGenerating, loaded: true, connectionError: '' }
        })
        const activeGroupId = get().activeGroupId
        if (activeGroupId) await get().refreshGroupConversation(activeGroupId)
        else {
          const activeId = get().activeBotId
          if (activeId) await get().refreshConversation(activeId)
        }
      } catch (error) {
        handleError(error, token)
        if (current(token)) set({ loaded: true, connectionError: error instanceof Error ? error.message : t('无法刷新工作区') })
      }
    },

    refreshConversation: async (id) => {
      const token = get().session?.token
      if (!token) return
      const started = revision
      const requestID = (conversationRequests.get(id) ?? 0) + 1
      conversationRequests.set(id, requestID)
      try {
        const [latest, runs] = await retryRefresh(token, () => Promise.all([api.messages(token, id), api.runs(token, id)]))
        if (!current(token) || started !== revision || conversationRequests.get(id) !== requestID || !get().bots.some((bot) => bot.id === id)) return
        const pending = runs.find((run) => run.status === 'running') ?? runs.filter((run) => run.status === 'queued').at(-1)
        set((state) => {
          const previous = state.messages[id] ?? []
          const earliest = latest[0]?.id
          const previousOlder = earliest ? previous.filter((message) => Number(message.id) < Number(earliest)) : []
          const pendingLocal = previous.filter((message) => message.pending && !latest.some((saved) => saved.role === message.role && !!message.runId && saved.runId === message.runId && saved.content === message.content && (saved.attachments?.length ?? 0) === (message.attachments?.length ?? 0)))
          for (const message of previous) {
            if (message.pending && !pendingLocal.includes(message)) releaseLocalUrls(message.id)
          }
          const hasOlder = previousOlder.length ? state.hasOlder[id] : latest.length === 100
          const running = !!pending || sending.has(id)
          const streamSegments = { ...state.streamSegments }
          const streamRuns = { ...state.streamRuns }
          const displayed = (streamSegments[id] ?? []).filter((segment) => segment.content.trim() !== '')
          const persisted = displayed.length > 0 && displayed.every((segment) => latest.some((message) => message.runId === streamRuns[id] && message.role === 'assistant' && message.content.startsWith(segment.content)))
          if (persisted || (!running && displayed.length === 0)) {
            delete streamSegments[id]
            delete streamRuns[id]
          }
          return {
            messages: { ...state.messages, [id]: [...previousOlder, ...latest, ...pendingLocal] },
            pendingRuns: { ...state.pendingRuns, [id]: pending?.id },
            generating: { ...state.generating, [id]: running },
            streamSegments,
            streamRuns,
            hasOlder: { ...state.hasOlder, [id]: hasOlder },
          }
        })
        const bot = get().bots.find((item) => item.id === id)
        if (bot) {
          notifyReplies('bot:' + id + ':', runs, bot.name, (runId) => latest
            .filter((message) => message.runId === runId && message.role === 'assistant')
            .map((message) => message.content)
            .join('\n'), () => {
              if (current(token)) get().selectBot(id)
            })
        }
        if (pending && streams.get(id)?.runId !== pending.id) void watchRun(token, id, pending.id)
        const handoff = runs.find((run) => !!run.handoffBotId && run.status !== 'queued' && run.status !== 'running' && !handledHandoffs.has(run.id))
        const targetId = handoff?.handoffBotId
        if (targetId && current(token) && get().activeBotId === id && !get().activeGroupId && get().bots.some((bot) => bot.id === targetId)) {
          markHandoffSeen(handoff!.id)
          set({ activeBotId: targetId, activeGroupId: '' })
          void get().refreshConversation(targetId)
        }
      } catch (error) {
        handleError(error, token)
        if (current(token) && !(error instanceof ApiError && error.status === 404)) set({ connectionError: error instanceof Error ? error.message : t('无法刷新对话') })
      }
    },

    loadOlder: async (id) => {
      const first = get().messages[id]?.[0]
      if (!first) return
      await action(async (token) => {
        const older = await api.messages(token, id, first.id)
        if (!current(token) || !get().bots.some((bot) => bot.id === id)) return
        set((state) => {
          const existing = state.messages[id] ?? []
          const ids = new Set(existing.map((message) => message.id))
          return {
            messages: { ...state.messages, [id]: [...older.filter((message) => !ids.has(message.id)), ...existing] },
            hasOlder: { ...state.hasOlder, [id]: older.length === 100 },
          }
        })
      })
    },

    selectBot: (id) => {
      if (!get().bots.some((bot) => bot.id === id)) return
      set({ activeBotId: id, activeGroupId: '' })
      void get().refreshConversation(id)
    },

    selectGroup: (id) => {
      if (!get().groups.some((group) => group.id === id)) return
      set({ activeGroupId: id })
      void get().refreshGroupConversation(id)
    },

    refreshGroupConversation: async (id) => {
      const token = get().session?.token
      if (!token) return
      const started = revision
      const requestID = (groupConversationRequests.get(id) ?? 0) + 1
      groupConversationRequests.set(id, requestID)
      try {
        const [latest, runs] = await retryRefresh(token, () => Promise.all([api.groupMessages(token, id), api.groupRuns(token, id)]))
        if (!current(token) || started !== revision || groupConversationRequests.get(id) !== requestID || !get().groups.some((group) => group.id === id)) return
        const pending = runs.find((run) => run.status === 'running') ?? runs.filter((run) => run.status === 'queued').at(-1)
        set((state) => {
          const previous = state.groupMessages[id] ?? []
          const pendingLocal = previous.filter((message) => message.pending)
          const running = !!pending || groupSending.has(id)
          const groupLiveTurns = { ...state.groupLiveTurns }
          const groupStreamRuns = { ...state.groupStreamRuns }
          if (!running) {
            delete groupLiveTurns[id]
            delete groupStreamRuns[id]
          }
          return {
            groupMessages: { ...state.groupMessages, [id]: [...latest, ...pendingLocal] },
            groupPendingRuns: { ...state.groupPendingRuns, [id]: pending?.id },
            groupGenerating: { ...state.groupGenerating, [id]: running },
            groupLiveTurns,
            groupStreamRuns,
          }
        })
        const group = get().groups.find((item) => item.id === id)
        if (group) {
          notifyReplies('group:' + id + ':', runs, group.name, (runId) => latest
            .filter((message) => message.runId === runId && message.senderType === 'bot' && message.visibility !== 'internal' && message.visibility !== 'private')
            .map((message) => message.content)
            .join('\n'), () => {
              if (current(token)) get().selectGroup(id)
            })
        }
        if (pending && groupStreams.get(id)?.runId !== pending.id) void watchGroupRun(token, id, pending.id)
      } catch (error) {
        handleError(error, token)
        if (current(token) && !(error instanceof ApiError && error.status === 404)) set({ connectionError: error instanceof Error ? error.message : t('无法刷新群聊') })
      }
    },

    createGroup: (form) => action(async (token) => {
      const group = await api.createGroup(token, form)
      if (current(token)) {
        revision++
        set((state) => ({
          groups: [group, ...state.groups],
          activeGroupId: group.id,
          groupMessages: { ...state.groupMessages, [group.id]: [] },
        }))
      }
      return group.id
    }),

    updateGroup: (id, form) => action(async (token) => {
      const group = await api.updateGroup(token, id, form)
      if (!current(token)) return
      revision++
      set((state) => ({ groups: state.groups.map((item) => item.id === id ? group : item) }))
    }),

    deleteGroup: (id) => action(async (token) => {
      await api.deleteGroup(token, id)
      if (!current(token)) return
      revision++
      stopGroupStream(id)
      groupConversationRequests.delete(id)
      set((state) => {
        const groups = state.groups.filter((group) => group.id !== id)
        const groupMessages = { ...state.groupMessages }
        delete groupMessages[id]
        const groupLiveTurns = { ...state.groupLiveTurns }
        delete groupLiveTurns[id]
        const groupStreamRuns = { ...state.groupStreamRuns }
        delete groupStreamRuns[id]
        return { groups, groupMessages, groupLiveTurns, groupStreamRuns, activeGroupId: state.activeGroupId === id ? '' : state.activeGroupId }
      })
    }),

    sendGroupMessage: (id, content, attachments) => action(async (token) => {
      const text = content.trim()
      if ((!text && !attachments.length) || groupSending.has(id)) return false
      requestReplyPermission()
      groupSending.add(id)
      const localId = `local-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
      const optimistic: GroupMessage = { id: localId, groupId: id, senderType: 'user', content: text, createdAt: Date.now(), attachments: localAttachmentsFor(localId, attachments), pending: true }
      set((state) => ({
        groupMessages: { ...state.groupMessages, [id]: [...(state.groupMessages[id] ?? []), optimistic] },
        groupGenerating: { ...state.groupGenerating, [id]: true },
      }))
      try {
        token = await tokenForSend(token)
        const result = await api.groupSend(token, id, text, attachments)
        if (current(token)) {
          revision++
          set((state) => ({
            groupMessages: { ...state.groupMessages, [id]: (state.groupMessages[id] ?? []).map((message) => message.id === localId ? result.message : message) },
            groupPendingRuns: { ...state.groupPendingRuns, [id]: result.run.id },
            groupGenerating: { ...state.groupGenerating, [id]: true },
          }))
          trackReply('group:' + id + ':' + result.run.id)
          if (groupStreams.get(id)?.runId !== result.run.id) void watchGroupRun(token, id, result.run.id)
          void get().refreshGroupConversation(id)
        }
        releaseLocalUrls(localId)
        return true
      } catch (error) {
        set((state) => ({ groupMessages: { ...state.groupMessages, [id]: (state.groupMessages[id] ?? []).filter((message) => message.id !== localId) } }))
        releaseLocalUrls(localId)
        throw error
      } finally {
        groupSending.delete(id)
        if (current(token)) set((state) => ({ groupGenerating: { ...state.groupGenerating, [id]: !!state.groupPendingRuns[id] } }))
      }
    }),

    stopGroupGenerating: (id) => action(async (token) => {
      const run = get().groupPendingRuns[id]
      if (!run) return
      stopGroupStream(id)
      await api.groupCancel(token, id, run)
      if (current(token)) await get().refreshGroupConversation(id)
    }),

    createBot: (form) => action(async (token) => {
      const bot = await api.createBot(token, form)
      if (current(token)) {
        revision++
        set((state) => ({ bots: [bot, ...state.bots], activeBotId: bot.id, activeGroupId: '', messages: { ...state.messages, [bot.id]: [] } }))
      }
      return bot.id
    }),

    updateBot: (id, form) => action(async (token) => {
      const bot = await api.updateBot(token, id, form)
      if (!current(token)) return
      revision++
      set((state) => ({ bots: state.bots.map((item) => item.id === id ? { ...item, ...bot } : item) }))
    }),

    deleteBot: (id) => action(async (token) => {
      await api.deleteBot(token, id)
      if (!current(token)) return
      revision++
      stopStream(id)
      conversationRequests.delete(id)
      for (const message of get().messages[id] ?? []) if (message.pending) releaseLocalUrls(message.id)
      set((state) => {
        const bots = state.bots.filter((bot) => bot.id !== id)
        const messages = { ...state.messages }
        delete messages[id]
        const streamSegments = { ...state.streamSegments }
        delete streamSegments[id]
        const streamRuns = { ...state.streamRuns }
        delete streamRuns[id]
        return { bots, messages, streamSegments, streamRuns, activeBotId: state.activeBotId === id ? bots[0]?.id ?? '' : state.activeBotId }
      })
    }),

    sendMessage: (id, content, attachments) => action(async (token) => {
      const text = content.trim()
      if ((!text && !attachments.length) || sending.has(id)) return false
      requestReplyPermission()
      sending.add(id)
      const localId = `local-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
      const optimistic: Message = { id: localId, role: 'user', content: text, createdAt: Date.now(), attachments: localAttachmentsFor(localId, attachments), pending: true }
      set((state) => ({
        messages: { ...state.messages, [id]: [...(state.messages[id] ?? []), optimistic] },
        generating: { ...state.generating, [id]: true },
      }))
      let confirmed = false
      try {
        if ((get().streamSegments[id] ?? []).some((segment) => segment.content.trim())) await get().refreshConversation(id)
        token = await tokenForSend(token)
        const run = await api.send(token, id, text, attachments)
        confirmed = true
        if (current(token)) {
          revision++
          set((state) => ({
            messages: { ...state.messages, [id]: (state.messages[id] ?? []).map((message) => message.id === localId ? { ...message, runId: run.id } : message) },
            pendingRuns: { ...state.pendingRuns, [id]: run.id },
            generating: { ...state.generating, [id]: true },
          }))
          trackReply('bot:' + id + ':' + run.id)
          if (streams.get(id)?.runId !== run.id) void watchRun(token, id, run.id)
          void get().refreshConversation(id)
        }
        return true
      } catch (error) {
        set((state) => ({ messages: { ...state.messages, [id]: (state.messages[id] ?? []).filter((message) => message.id !== localId) } }))
        throw error
      } finally {
        if (!confirmed) releaseLocalUrls(localId)
        sending.delete(id)
        if (current(token)) set((state) => ({ generating: { ...state.generating, [id]: !!state.pendingRuns[id] } }))
      }
    }),

    resendMessage: (id, messageId, content) => action(async (token) => {
      const text = content.trim()
      const currentMessages = get().messages[id] ?? []
      const index = currentMessages.findIndex((message) => message.id === messageId)
      if (index < 0) return
      const original = currentMessages[index]
      if (!text && !original.attachments?.length) throw new Error(t('消息内容不能为空'))
      if (get().generating[id] || sending.has(id)) throw new Error(t('当前还有任务未完成，请稍后再修改'))
      requestReplyPermission()
      sending.add(id)
      try {
        token = await tokenForSend(token)
        const run = await api.resend(token, id, messageId, text)
        if (current(token)) {
          revision++
          const edited: Message = { ...original, content: text, runId: run.id, pending: false }
          set((state) => ({
            messages: { ...state.messages, [id]: [...(state.messages[id] ?? []).slice(0, index), edited] },
            pendingRuns: { ...state.pendingRuns, [id]: run.id },
            generating: { ...state.generating, [id]: true },
          }))
          trackReply('bot:' + id + ':' + run.id)
          if (streams.get(id)?.runId !== run.id) void watchRun(token, id, run.id)
          void get().refreshConversation(id)
        }
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) throw new Error(t('当前还有任务未完成，请稍后再修改'))
        throw error
      } finally {
        sending.delete(id)
        if (current(token)) set((state) => ({ generating: { ...state.generating, [id]: !!state.pendingRuns[id] } }))
      }
    }),

    stopGenerating: (id) => action(async (token) => {
      const run = get().pendingRuns[id]
      if (!run) return
      stopStream(id)
      await api.cancel(token, id, run)
      if (current(token)) await get().refreshConversation(id)
    }),
  }
})
