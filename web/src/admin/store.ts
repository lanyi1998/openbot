import { create } from 'zustand'
import { needsRenewal } from '../lib/session'
import { adminRequest, adminSessions } from './request'
import type { AdminSession } from './types'

interface AdminState {
  session: AdminSession | null
  login: (username: string, password: string, remember: boolean) => Promise<void>
  logout: () => void
  renewSession: () => Promise<void>
  syncSession: () => void
}

export const useAdminStore = create<AdminState>((set, get) => {
  let renewal: Promise<void> | undefined

  return {
    session: adminSessions.read(),
    async login(username, password, remember) {
      const data = await adminRequest<{ token: string; mustChangePassword: boolean }>('/login', undefined, {
        method: 'POST', body: JSON.stringify({ username, password }),
      })
      const session = { ...data, username, remember }
      adminSessions.write(session)
      adminSessions.clear(!remember)
      renewal = undefined
      set({ session })
    },
    logout() {
      const session = get().session
      if (session && adminSessions.read()?.token === session.token) adminSessions.clear(session.remember)
      renewal = undefined
      set({ session: null })
    },
    syncSession() {
      const session = get().session
      if (!session?.remember) return
      const saved = adminSessions.read()
      if (saved?.username !== session.username) get().logout()
      else if (saved.token !== session.token || saved.mustChangePassword !== session.mustChangePassword) set({ session: saved })
    },
    async renewSession() {
      const session = get().session
      if (!session || session.mustChangePassword || !needsRenewal(session.token)) return
      if (renewal) return renewal
      const pending = adminRequest<{ token?: string }>('/session/renew', session.token, {
        method: 'POST', signal: AbortSignal.timeout(5000),
      }).then(({ token }) => {
        if (!token || get().session !== session || adminSessions.read()?.token !== session.token) return
        const updated = { ...session, token }
        adminSessions.write(updated)
        set({ session: updated })
      }).catch(() => {
        // 鉴权错误由 adminRequest 处理，网络错误时沿用原凭证。
      }).finally(() => {
        if (renewal === pending) renewal = undefined
      })
      renewal = pending
      return pending
    },
  }
})
