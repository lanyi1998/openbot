import { sessionStorageFor } from './session'
import { t, translateServerMessage } from './i18n'
import type { Bot, BotFileEntry, BotForm, BotLLMInput, BotLLMSettings, GroupChat, GroupForm, GroupMessage, GroupRoutine, GroupRun, GroupStreamEvent, LLMInput, Message, Routine, RoutineForm, ShareLink, ShareMessage, ShareMeta, ShareStreamEvent, UserProfile } from './types'

export interface Session {
  token: string
  login: string
  remember: boolean
}

export interface BotChannel {
  kind: string
  name: string
  id: string
  status: 'off' | 'waiting' | 'scanned' | 'verify' | 'confirm' | 'connected' | 'expired' | 'paused'
  qr?: string
  error?: string
  step: {
    input?: 'secret' | 'digits' | 'confirm' | 'text'
    label?: string
    action?: string
    help?: string
    detail?: string
    link?: string
    linkLabel?: string
    poll?: boolean
  }
}

export interface Run {
  id: string
  status: 'queued' | 'running' | 'completed' | 'failed' | 'cancelled'
  handoffBotId?: string
}

export interface RunStreamEvent {
  delta?: string
  segment?: number
  createdAt?: number
  reset?: boolean
  done?: boolean
  status?: string
}

type ServerMessage = Omit<Message, 'id' | 'createdAt'> & { id: number; createdAt: string }
type ServerGroupMessage = Omit<GroupMessage, 'id' | 'createdAt'> & { id: number; createdAt: string }
type ServerGroup = Omit<GroupChat, 'createdAt' | 'updatedAt' | 'lastMessage'> & {
  createdAt: string
  updatedAt: string
  lastMessage?: ServerGroupMessage
}
type ServerBot = Omit<Bot, 'createdAt' | 'lastMessage' | 'pendingRun'> & {
  createdAt: string
  lastMessage?: ServerMessage
  pendingRun?: Run
}

export const sessionKey = 'openbot-session'
// 默认走同源 /api；独立部署跨域服务时通过 VITE_API_BASE_URL 指定后端地址。
export const apiBase = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/+$/, '')

export const { read: readSession, write: writeSession, clear: clearSession } = sessionStorageFor<Session>(sessionKey, 'login')

export class ApiError extends Error {
  constructor(public readonly status: number, message: string) {
    super(message)
  }
}

async function requestResponse(path: string, token?: string, options?: RequestInit): Promise<Response> {
  const headers = new Headers(options?.headers)
  if (token) headers.set('Authorization', `Bearer ${token}`)
  if (token && options?.method === 'POST') {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (zone) headers.set('X-Time-Zone', zone)
  }
  if (options?.body && !(options.body instanceof FormData)) headers.set('Content-Type', 'application/json')

  let response: Response
  try {
    response = await fetch(`${apiBase}/api/v1${path}`, { ...options, headers, redirect: 'error', cache: options?.cache ?? 'no-store' })
  } catch {
    throw new ApiError(0, t('暂时无法连接 OpenBot 服务，请稍后重试'))
  }
  if (!response.ok) {
    const messages: Record<number, string> = {
      400: t('请检查输入内容'),
      401: t('账号或密码错误，或登录已失效'),
      404: t('该资源已不存在'),
      409: t('名称已存在，或当前任务状态已变化，请重试'),
      413: t('附件超出大小限制'),
      500: t('服务暂时无法处理请求'),
    }
    throw new ApiError(response.status, messages[response.status] ?? t('请求失败，请稍后重试'))
  }
  return response
}

async function request<T>(path: string, token?: string, options?: RequestInit): Promise<T> {
  const response = await requestResponse(path, token, options)
  const result = await response.json() as { code: number; msg: string; data: T }
  if (result.code !== 200) throw new ApiError(result.code, translateServerMessage(result.msg) || t('请求失败，请稍后重试'))
  return result.data
}

function toMessage(message: ServerMessage): Message {
  return { ...message, id: String(message.id), createdAt: Date.parse(message.createdAt) }
}

function toGroupMessage(message: ServerGroupMessage): GroupMessage {
  return { ...message, id: String(message.id), createdAt: Date.parse(message.createdAt) }
}

function toGroup(group: ServerGroup): GroupChat {
  return {
    ...group,
    createdAt: Date.parse(group.createdAt),
    updatedAt: Date.parse(group.updatedAt),
    lastMessage: group.lastMessage ? toGroupMessage(group.lastMessage) : undefined,
  }
}

function toBot(bot: ServerBot): Bot {
  return {
    ...bot,
    createdAt: Date.parse(bot.createdAt),
    lastMessage: bot.lastMessage ? toMessage(bot.lastMessage) : undefined,
  }
}

export const api = {
  botChannels(token: string, botId: string) {
    return request<BotChannel[]>(`/bots/${botId}/channels`, token)
  },
  changeChannel(token: string, botId: string, channel: BotChannel, action: string, code = '', signal?: AbortSignal) {
    return request<BotChannel>(`/bots/${botId}/channels/${channel.kind}`, token, {
      method: 'POST', signal, body: JSON.stringify({ id: channel.id, action, code }),
    })
  },
  async login(login: string, password: string, remember: boolean): Promise<Session> {
    const data = await request<{ token: string }>('/login', undefined, {
      method: 'POST',
      body: JSON.stringify({ login, password }),
    })
    return { token: data.token, login, remember }
  },
  renewSession(token: string) {
    return request<{ token?: string }>('/session/renew', token, { method: 'POST', signal: AbortSignal.timeout(5000) })
  },
  async listBots(token: string): Promise<Bot[]> {
    const bots = await request<ServerBot[]>('/bots', token)
    return bots.map(toBot)
  },
  async createBot(token: string, form: BotForm) {
    return toBot(await request<ServerBot>('/bots', token, { method: 'POST', body: JSON.stringify(form) }))
  },
  async updateBot(token: string, botId: string, form: BotForm) {
    return toBot(await request<ServerBot>(`/bots/${botId}`, token, { method: 'PUT', body: JSON.stringify(form) }))
  },
  deleteBot(token: string, botId: string) {
    return request<null>(`/bots/${botId}`, token, { method: 'DELETE' })
  },
  async messages(token: string, botId: string, before?: string) {
    const path = `/bots/${botId}/messages${before ? `?before=${encodeURIComponent(before)}` : ''}`
    return (await request<ServerMessage[]>(path, token)).map(toMessage)
  },
  runs(token: string, botId: string) {
    return request<Run[]>(`/bots/${botId}/runs`, token)
  },
  send(token: string, botId: string, content: string, files: File[] = []) {
    if (!files.length) return request<Run>(`/bots/${botId}/messages`, token, { method: 'POST', body: JSON.stringify({ content }) })
    const body = new FormData()
    body.append('content', content)
    for (const file of files) body.append('files', file, file.name)
    return request<Run>(`/bots/${botId}/messages`, token, { method: 'POST', body })
  },
  resend(token: string, botId: string, messageId: string, content: string) {
    return request<Run>(`/bots/${botId}/messages/${messageId}/resend`, token, { method: 'POST', body: JSON.stringify({ content }) })
  },
  botFiles(token: string, botId: string, scope: string, path = '') {
    const query = new URLSearchParams({ scope })
    if (path) query.set('path', path)
    return request<BotFileEntry[]>(`/bots/${botId}/files?${query}`, token)
  },
  uploadBotFiles(token: string, botId: string, scope: string, path: string, files: File[], paths?: string[]) {
    const body = new FormData()
    body.append('scope', scope)
    body.append('path', path)
    for (const file of files) body.append('files', file, file.name)
    if (paths) for (const item of paths) body.append('paths', item)
    return request<BotFileEntry[]>(`/bots/${botId}/files`, token, { method: 'POST', body })
  },
  saveBotFile(token: string, botId: string, scope: string, path: string, content: string) {
    return request<BotFileEntry>(`/bots/${botId}/files?${new URLSearchParams({ scope })}`, token, { method: 'PUT', body: JSON.stringify({ path, content }) })
  },
  async downloadBotFile(token: string, botId: string, scope: string, path: string) {
    const query = new URLSearchParams({ scope, path })
    const response = await requestResponse(`/bots/${botId}/files/download?${query}`, token, { cache: 'no-store' })
    return response.blob()
  },
  deleteBotFile(token: string, botId: string, scope: string, path: string) {
    const query = new URLSearchParams({ scope, path })
    return request<null>(`/bots/${botId}/files?${query}`, token, { method: 'DELETE' })
  },
  async attachment(token: string, botId: string, attachmentId: string, inline = false, signal?: AbortSignal) {
    const path = `/bots/${botId}/attachments/${attachmentId}${inline ? '?inline=1' : ''}`
    const response = await requestResponse(path, token, { signal, cache: 'default' })
    return response.blob()
  },
  shares(token: string) {
    return request<(Omit<ShareLink, 'createdAt'> & { createdAt: string })[]>('/shares', token).then((items) => items.map((item) => ({ ...item, createdAt: Date.parse(item.createdAt) })))
  },
  createShare(token: string, targetType: 'bot' | 'group', targetId: string) {
    return request<Omit<ShareLink, 'createdAt'> & { createdAt: string }>('/shares', token, { method: 'POST', body: JSON.stringify({ targetType, targetId }) }).then((item) => ({ ...item, createdAt: Date.parse(item.createdAt) }))
  },
  deleteShare(token: string, shareId: string) {
    return request<null>(`/shares/${shareId}`, token, { method: 'DELETE' })
  },
  shareMeta(shareToken: string) {
    return request<ShareMeta>(`/shares/${encodeURIComponent(shareToken)}`)
  },
  async shareMessages(shareToken: string, before?: string) {
    const query = before ? `?before=${encodeURIComponent(before)}` : ''
    const items = await request<(Omit<ShareMessage, 'id' | 'createdAt'> & { id: number | string; createdAt: string })[]>(`/shares/${encodeURIComponent(shareToken)}/messages${query}`)
    return items.map((item) => ({ ...item, id: String(item.id), createdAt: Date.parse(item.createdAt) })) as ShareMessage[]
  },
  async shareAttachment(shareToken: string, attachmentId: string, inline = false) {
    const response = await requestResponse(`/shares/${encodeURIComponent(shareToken)}/attachments/${encodeURIComponent(attachmentId)}${inline ? '?inline=1' : ''}`, undefined, { cache: 'no-store' })
    return response.blob()
  },
  async streamShare(shareToken: string, runId: string, onEvent: (event: ShareStreamEvent) => void, signal?: AbortSignal) {
    const response = await requestResponse(`/shares/${encodeURIComponent(shareToken)}/stream?runId=${encodeURIComponent(runId)}`, undefined, { signal })
    if (!response.body) return
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      let index = buffer.indexOf('\n\n')
      while (index >= 0) {
        const frame = buffer.slice(0, index)
        buffer = buffer.slice(index + 2)
        for (const line of frame.split('\n')) {
          if (!line.startsWith('data:')) continue
          try { onEvent(JSON.parse(line.slice(5).trim()) as ShareStreamEvent) } catch { /* ignore malformed frame */ }
        }
        index = buffer.indexOf('\n\n')
      }
    }
  },
  profile(token: string) {
    return request<UserProfile>('/profile', token)
  },
  clearWorkspace(token: string) {
    return request<null>('/profile/clear', token, { method: 'POST' })
  },
  saveProfile(token: string, name: string, llms: LLMInput[]) {
    return request<UserProfile>('/profile', token, { method: 'PUT', body: JSON.stringify({ name, llms }) })
  },
  testProfileLLM(token: string, input: { id?: string; apiFormat: string; baseUrl: string; model: string; apiKey: string }) {
    return request<{ ok: boolean; message: string }>('/profile/llms/test', token, { method: 'POST', body: JSON.stringify(input) })
  },
  profileLLMModels(token: string, input: LLMInput) {
    return request<{ ok: boolean; message?: string; models: string[] }>('/profile/llms/models', token, { method: 'POST', body: JSON.stringify(input) })
  },
  botLLM(token: string, botId: string) {
    return request<BotLLMSettings>(`/bots/${botId}/llm`, token)
  },
  saveBotLLM(token: string, botId: string, input: BotLLMInput) {
    return request<BotLLMSettings>(`/bots/${botId}/llm`, token, { method: 'PUT', body: JSON.stringify(input) })
  },
  routines(token: string, botId: string) {
    return request<Routine[]>(`/bots/${botId}/routines`, token)
  },
  createRoutine(token: string, botId: string, form: RoutineForm) {
    return request<Routine>(`/bots/${botId}/routines`, token, { method: 'POST', body: JSON.stringify(form) })
  },
  saveRoutine(token: string, botId: string, routineId: string, form: RoutineForm) {
    return request<Routine>(`/bots/${botId}/routines/${routineId}`, token, { method: 'PUT', body: JSON.stringify(form) })
  },
  deleteRoutine(token: string, botId: string, routineId: string) {
    return request<null>(`/bots/${botId}/routines/${routineId}`, token, { method: 'DELETE' })
  },
  groups(token: string) {
    return request<ServerGroup[]>('/groups', token).then((items) => items.map(toGroup))
  },
  createGroup(token: string, form: GroupForm) {
    return request<ServerGroup>('/groups', token, { method: 'POST', body: JSON.stringify(form) }).then(toGroup)
  },
  updateGroup(token: string, groupId: string, form: GroupForm) {
    return request<ServerGroup>(`/groups/${groupId}`, token, { method: 'PUT', body: JSON.stringify(form) }).then(toGroup)
  },
  deleteGroup(token: string, groupId: string) {
    return request<null>(`/groups/${groupId}`, token, { method: 'DELETE' })
  },
  async groupMessages(token: string, groupId: string, before?: string) {
    const path = `/groups/${groupId}/messages${before ? `?before=${encodeURIComponent(before)}` : ''}`
    return (await request<ServerGroupMessage[]>(path, token)).map(toGroupMessage)
  },
  async groupSend(token: string, groupId: string, content: string, files: File[] = []) {
    let result: { message: ServerGroupMessage; run: Run }
    if (!files.length) {
      result = await request<{ message: ServerGroupMessage; run: Run }>(`/groups/${groupId}/messages`, token, { method: 'POST', body: JSON.stringify({ content }) })
    } else {
      const body = new FormData()
      body.append('content', content)
      for (const file of files) body.append('files', file, file.name)
      result = await request<{ message: ServerGroupMessage; run: Run }>(`/groups/${groupId}/messages`, token, { method: 'POST', body })
    }
    return { message: toGroupMessage(result.message), run: result.run }
  },
  async groupAttachment(token: string, groupId: string, attachmentId: string, inline = false, signal?: AbortSignal) {
    const path = `/groups/${groupId}/attachments/${attachmentId}${inline ? '?inline=1' : ''}`
    const response = await requestResponse(path, token, { signal, cache: 'default' })
    return response.blob()
  },
  groupRoutines(token: string, groupId: string) {
    return request<GroupRoutine[]>(`/groups/${groupId}/routines`, token)
  },
  createGroupRoutine(token: string, groupId: string, form: RoutineForm) {
    return request<GroupRoutine>(`/groups/${groupId}/routines`, token, { method: 'POST', body: JSON.stringify(form) })
  },
  saveGroupRoutine(token: string, groupId: string, routineId: string, form: RoutineForm) {
    return request<GroupRoutine>(`/groups/${groupId}/routines/${routineId}`, token, { method: 'PUT', body: JSON.stringify(form) })
  },
  deleteGroupRoutine(token: string, groupId: string, routineId: string) {
    return request<null>(`/groups/${groupId}/routines/${routineId}`, token, { method: 'DELETE' })
  },
  groupFiles(token: string, groupId: string, path = '') {
    const query = new URLSearchParams()
    if (path) query.set('path', path)
    const suffix = query.toString() ? `?${query}` : ''
    return request<BotFileEntry[]>(`/groups/${groupId}/files${suffix}`, token)
  },
  uploadGroupFiles(token: string, groupId: string, path: string, files: File[], paths?: string[]) {
    const body = new FormData()
    body.append('path', path)
    for (const file of files) body.append('files', file, file.name)
    if (paths) for (const item of paths) body.append('paths', item)
    return request<BotFileEntry[]>(`/groups/${groupId}/files`, token, { method: 'POST', body })
  },
  saveGroupFile(token: string, groupId: string, path: string, content: string) {
    return request<BotFileEntry>(`/groups/${groupId}/files`, token, { method: 'PUT', body: JSON.stringify({ path, content }) })
  },
  async downloadGroupFile(token: string, groupId: string, path: string) {
    const query = new URLSearchParams({ path })
    const response = await requestResponse(`/groups/${groupId}/files/download?${query}`, token, { cache: 'no-store' })
    return response.blob()
  },
  deleteGroupFile(token: string, groupId: string, path: string) {
    const query = new URLSearchParams({ path })
    return request<null>(`/groups/${groupId}/files?${query}`, token, { method: 'DELETE' })
  },
  groupRuns(token: string, groupId: string) {
    return request<GroupRun[]>(`/groups/${groupId}/runs`, token)
  },
  groupCancel(token: string, groupId: string, runId: string) {
    return request<null>(`/groups/${groupId}/runs/${runId}/cancel`, token, { method: 'POST' })
  },
  async streamGroupRun(token: string, groupId: string, runId: string, onEvent: (event: GroupStreamEvent) => void, signal?: AbortSignal) {
    const response = await requestResponse(`/groups/${groupId}/runs/${runId}/stream`, token, { signal })
    if (!response.body) return
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      let index = buffer.indexOf('\n\n')
      while (index >= 0) {
        const frame = buffer.slice(0, index)
        buffer = buffer.slice(index + 2)
        for (const line of frame.split('\n')) {
          if (!line.startsWith('data:')) continue
          try { onEvent(JSON.parse(line.slice(5).trim()) as GroupStreamEvent) } catch { /* ignore malformed frame */ }
        }
        index = buffer.indexOf('\n\n')
      }
    }
  },
  cancel(token: string, botId: string, runId: string) {
    return request<null>(`/bots/${botId}/runs/${runId}/cancel`, token, { method: 'POST' })
  },
  async streamRun(token: string, botId: string, runId: string, onEvent: (event: RunStreamEvent) => void, signal?: AbortSignal) {
    const response = await requestResponse(`/bots/${botId}/runs/${runId}/stream`, token, { signal })
    if (!response.body) return
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      let index = buffer.indexOf('\n\n')
      while (index >= 0) {
        const frame = buffer.slice(0, index)
        buffer = buffer.slice(index + 2)
        for (const line of frame.split('\n')) {
          if (!line.startsWith('data:')) continue
          try { onEvent(JSON.parse(line.slice(5).trim()) as RunStreamEvent) } catch { /* ignore malformed frame */ }
        }
        index = buffer.indexOf('\n\n')
      }
    }
  },
}
