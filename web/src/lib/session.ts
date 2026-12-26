import { useEffect } from 'react'

export function sessionStorageFor<T extends { token: string; remember: boolean }>(key: string, identity: keyof T) {
  function read(): T | null {
    try {
      const temporary = sessionStorage.getItem(key)
      const saved = JSON.parse(temporary ?? localStorage.getItem(key) ?? 'null') as T | null
      return saved?.token && saved[identity] ? { ...saved, remember: temporary === null } : null
    } catch {
      return null
    }
  }

  function write(session: T) {
    const storage = session.remember ? localStorage : sessionStorage
    storage.setItem(key, JSON.stringify(session))
  }

  function clear(remember: boolean) {
    const storage = remember ? localStorage : sessionStorage
    storage.removeItem(key)
  }

  return { read, write, clear }
}

export function needsRenewal(token: string) {
  try {
    const payload = token.split('.')[1].replace(/-/g, '+').replace(/_/g, '/')
    const { exp } = JSON.parse(atob(payload))
    const remaining = exp * 1000 - Date.now()
    return remaining > 0 && remaining < 7 * 24 * 60 * 60 * 1000
  } catch {
    return false
  }
}

interface SessionActions {
  renewSession: () => Promise<void>
  syncSession: () => void
}

export function useSessionEvents(sessionKey: string, getState: () => SessionActions) {
  useEffect(() => {
    function renewWhenVisible() {
      if (document.visibilityState === 'visible') void getState().renewSession()
    }
    function onStorage(event: StorageEvent) {
      if (event.key === sessionKey || event.key === null) getState().syncSession()
    }
    renewWhenVisible()
    document.addEventListener('visibilitychange', renewWhenVisible)
    window.addEventListener('storage', onStorage)
    return () => {
      document.removeEventListener('visibilitychange', renewWhenVisible)
      window.removeEventListener('storage', onStorage)
    }
  }, [sessionKey, getState])
}
