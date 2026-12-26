import { t, translateServerMessage } from '../lib/i18n'
import { ApiError, apiBase } from '../lib/api'
import { sessionStorageFor } from '../lib/session'
import type { AdminSession } from './types'

export const adminSessionKey = 'openbot-admin-session'
export const adminSessions = sessionStorageFor<AdminSession>(adminSessionKey, 'username')

export async function adminRequest<T>(path: string, token?: string, options?: RequestInit): Promise<T> {
  const headers = new Headers(options?.headers)
  if (token) headers.set('Authorization', `Bearer ${token}`)
  if (options?.body && !(options.body instanceof FormData)) headers.set('Content-Type', 'application/json')
  let response: Response
  try {
    response = await fetch(`${apiBase}/api/v1/admin${path}`, { ...options, headers, redirect: 'error', cache: 'no-store' })
  } catch {
    throw new ApiError(0, t('暂时无法连接服务，请稍后重试'))
  }
  if (response.status === 401 && path !== '/login') {
    const current = adminSessions.read()
    if (current && current.token === token) {
      adminSessions.clear(current.remember)
      window.location.reload()
    }
    throw new ApiError(401, t('登录已失效，请重新登录'))
  }
  let payload: { code: number; msg: string; data: T }
  try {
    payload = await response.json() as { code: number; msg: string; data: T }
  } catch {
    throw new ApiError(response.status, t('服务返回异常，请稍后重试'))
  }
  if (!response.ok || payload.code !== 200) {
    if (response.status === 403 && payload.msg === '请先修改初始密码' && path !== '/login') {
      const current = adminSessions.read()
      if (current && current.token === token && !current.mustChangePassword) {
        adminSessions.write({ ...current, mustChangePassword: true })
        window.location.reload()
      }
    }
    throw new ApiError(payload.code || response.status, translateServerMessage(payload.msg) || t('请求失败，请稍后重试'))
  }
  return payload.data
}
