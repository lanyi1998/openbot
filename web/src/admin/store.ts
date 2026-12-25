import { create } from 'zustand'
import { adminApi, readAdminSession, writeAdminSession } from './api'
import type { AdminSession } from './types'

interface AdminState {
  session: AdminSession | null
  login: (username: string, password: string) => Promise<void>
  logout: () => void
}

export const useAdminStore = create<AdminState>((set) => ({
  session: readAdminSession(),
  async login(username, password) {
    const data = await adminApi.login(username, password)
    const session = { token: data.token, username, mustChangePassword: data.mustChangePassword }
    writeAdminSession(session)
    set({ session })
  },
  logout() {
    writeAdminSession(null)
    set({ session: null })
  },
}))
