import { t } from '../lib/i18n'
import { adminRequest as request } from './request'
import { useAdminStore } from './store'
import type { AdminLLMInput, AdminLLMModel, AdminMCPServer, AdminMCPInput, AdminMCPTool, AdminOverview, AdminRuntimePage, AdminSkill, AdminUserRow, AdminUsersPage } from './types'

async function adminRequest<T>(path: string, token: string, options?: RequestInit) {
  // 后台轮询只发 GET 请求，避免闲置页面自动续期。
  if (options?.method && options.method !== 'GET') {
    const { session, renewSession } = useAdminStore.getState()
    if (session?.token === token) {
      await renewSession()
      const current = useAdminStore.getState().session
      if (!current || current.username !== session.username) throw new Error(t('登录已失效，请重新登录'))
      token = current.token
    }
  }
  return request<T>(path, token, options)
}

export const adminApi = {
  changePassword(token: string, currentPassword: string, newPassword: string) {
    return adminRequest<{ ok: boolean }>('/password', token, { method: 'POST', body: JSON.stringify({ currentPassword, newPassword }) })
  },
  overview(token: string) {
    return adminRequest<AdminOverview>('/overview', token)
  },
  users(token: string, page: number) {
    return adminRequest<AdminUsersPage>(`/users?page=${page}`, token)
  },
  user(token: string, id: string) {
    return adminRequest<AdminUserRow>(`/users/${id}`, token)
  },
  createUser(token: string, input: { username: string; nickname: string; password: string }) {
    return adminRequest<AdminUserRow>('/users', token, { method: 'POST', body: JSON.stringify(input) })
  },
  updateUser(token: string, id: number, input: { username: string; nickname: string; password: string }) {
    return adminRequest<{ id: number; username: string; nickname: string }>(`/users/${id}`, token, { method: 'PUT', body: JSON.stringify(input) })
  },
  deleteUser(token: string, id: number) {
    return adminRequest<null>(`/users/${id}`, token, { method: 'DELETE' })
  },
  llmModels(token: string) {
    return adminRequest<AdminLLMModel[]>('/llm/models', token)
  },
  saveLLM(token: string, id: number | null, input: AdminLLMInput) {
    return adminRequest<AdminLLMModel>(id ? `/llm/models/${id}` : '/llm/models', token, { method: id ? 'PUT' : 'POST', body: JSON.stringify(input) })
  },
  deleteLLM(token: string, id: number) {
    return adminRequest<null>(`/llm/models/${id}`, token, { method: 'DELETE' })
  },
  testLLM(token: string, id: number | null, input: AdminLLMInput) {
    return adminRequest<{ ok: boolean; message: string }>('/llm/models/test', token, { method: 'POST', body: JSON.stringify({ id: id ?? 0, ...input }) })
  },
  fetchLLMModels(token: string, id: number | null, input: AdminLLMInput) {
    return adminRequest<{ models: string[] }>('/llm/models/fetch', token, { method: 'POST', body: JSON.stringify({ id: id ?? 0, ...input }) })
  },
  listAPIs(token: string) {
    return adminRequest<{ apis: GatewayAPI[]; baseUrl: string }>('/apis', token)
  },
  saveAPI(token: string, input: GatewayAPI) {
    return adminRequest<GatewayAPI>('/apis', token, { method: 'PUT', body: JSON.stringify(input) })
  },
  deleteAPI(token: string, id: string) {
    return adminRequest<null>(`/apis/${encodeURIComponent(id)}`, token, { method: 'DELETE' })
  },
  mcpList(token: string) {
    return adminRequest<AdminMCPServer[]>('/mcp', token)
  },
  saveMCP(token: string, input: AdminMCPInput) {
    return adminRequest<null>('/mcp', token, { method: 'PUT', body: JSON.stringify(input) })
  },
  testMCP(token: string, id: string) {
    return adminRequest<{ tools: AdminMCPTool[] }>('/mcp/test', token, { method: 'POST', body: JSON.stringify({ id }) })
  },
  deleteMCP(token: string, id: string) {
    return adminRequest<null>(`/mcp/${encodeURIComponent(id)}`, token, { method: 'DELETE' })
  },
  discoverMCPTools(token: string, id: string | undefined, endpoint: string, bearerToken: string) {
    return adminRequest<{ tools: AdminMCPTool[] }>('/mcp/discover', token, { method: 'POST', body: JSON.stringify({ id: id ?? '', endpoint, token: bearerToken }) })
  },
  skillList(token: string) {
    return adminRequest<AdminSkill[]>('/skills', token)
  },
  skillGet(token: string, name: string) {
    return adminRequest<{ name: string; content: string }>(`/skills/${encodeURIComponent(name)}`, token)
  },
  skillSave(token: string, name: string, content: string) {
    return adminRequest<{ name: string }>(`/skills/${encodeURIComponent(name)}`, token, { method: 'PUT', body: JSON.stringify({ content }) })
  },
  skillDelete(token: string, name: string) {
    return adminRequest<null>(`/skills/${encodeURIComponent(name)}`, token, { method: 'DELETE' })
  },
  skillSetEnabled(token: string, name: string, enabled: boolean) {
    return adminRequest<null>(`/skills/${encodeURIComponent(name)}/enabled`, token, { method: 'PUT', body: JSON.stringify({ enabled }) })
  },
  skillGenerate(token: string, prompt: string, name: string, apiId?: string) {
    return adminRequest<{ name: string; content: string }>(apiId ? '/apis/' + encodeURIComponent(apiId) + '/skills/generate' : '/skills/generate', token, { method: 'POST', body: JSON.stringify({ prompt, name }) })
  },
  skillUpload(token: string, file: File, name: string, overwrite: boolean) {
    const body = new FormData()
    body.append('file', file, file.name)
    if (name) body.append('name', name)
    body.append('overwrite', overwrite ? 'true' : 'false')
    return adminRequest<{ skills: string[] }>('/skills/upload', token, { method: 'POST', body })
  },
  runtime(token: string, params: { page: number; status: string; q: string }) {
    const query = new URLSearchParams({ page: String(params.page), status: params.status })
    if (params.q) query.set('q', params.q)
    return adminRequest<AdminRuntimePage>(`/runtime?${query}`, token)
  },
  clearRuntime(token: string, params: { status: string; q: string }) {
    const query = new URLSearchParams({ status: params.status })
    if (params.q) query.set('q', params.q)
    return adminRequest<{ deleted: number }>(`/runtime/clear?${query}`, token, { method: 'POST' })
  },
}

export interface GatewayAPI {
  id?: string
  name: string
  endpoint: string
  key?: string
  enabled?: boolean
  successCount?: number
  failureCount?: number
}
