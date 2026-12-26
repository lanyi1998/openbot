import { t } from '../lib/i18n'
import { useState } from 'react'
import { Navigate, NavLink, Route, Routes, useLocation } from 'react-router-dom'
import { Cpu, KeyRound, LayoutDashboard, LogOut, Menu, Plug, Sparkles, Users as UsersIcon, X } from 'lucide-react'
import Login from '../components/Login'
import LanguageToggle from '../components/LanguageToggle'
import { useSessionEvents } from '../lib/session'
import { adminSessionKey } from './request'
import { adminApi } from './api'
import { useAdminStore } from './store'
import { MessageDialog } from './ui'
import Overview from './pages/Overview'
import Users from './pages/Users'
import UserDetail from './pages/UserDetail'
import LLMSettings from './pages/LLMSettings'
import MCPServices from './pages/MCPServices'
import APIGateway from './pages/APIGateway'
import Skills from './pages/Skills'

const navigation = [
  { to: '/', label: t('概览'), icon: LayoutDashboard, end: true },
  { to: '/users', label: t('用户'), icon: UsersIcon },
  { to: '/llm', label: t('LLM 设置'), icon: Cpu },
  { to: '/mcp', label: t('MCP 服务'), icon: Plug },
  { to: '/apis', label: t('API 网关'), icon: KeyRound },
  { to: '/skills', label: 'Skills', icon: Sparkles },
]

function ChangePasswordDialog({ token, onClose, onChanged, forced = false, onLogout }: { token: string; onClose: () => void; onChanged: () => void; forced?: boolean; onLogout?: () => void }) {
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    if (newPassword.length < 6) { setError(t('新密码长度至少 6 个字符')); return }
    if (newPassword === currentPassword) { setError(t('新密码不能与当前密码相同')); return }
    if (newPassword === 'openbot') { setError(t('新密码不能使用默认密码')); return }
    if (newPassword !== confirmPassword) { setError(t('两次输入的新密码不一致')); return }
    setBusy(true)
    setError('')
    try {
      await adminApi.changePassword(token, currentPassword, newPassword)
      onChanged()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('修改密码失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="w-full max-w-md rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><KeyRound size={18} /></span>
            <div>
              <h2 className="text-base font-semibold">{forced ? t('修改初始密码') : t('修改密码')}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{forced ? t('首次登录必须修改默认密码后才能进入后台') : t('修改后需要使用新密码重新登录')}</p>
            </div>
          </div>
          {!forced && <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>}
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t("当前密码")}</span>
            <input type="password" required autoComplete="current-password" value={currentPassword} onChange={(event) => setCurrentPassword(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
          </label>
          <div className="grid gap-5 sm:grid-cols-2">
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("新密码")}</span>
              <input type="password" required autoComplete="new-password" value={newPassword} onChange={(event) => setNewPassword(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={t("至少 6 个字符")} />
            </label>
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("确认新密码")}</span>
              <input type="password" required autoComplete="new-password" value={confirmPassword} onChange={(event) => setConfirmPassword(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
            </label>
          </div>
          {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
          <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
            {forced && onLogout && <button type="button" className="btn btn-ghost mr-auto h-10 rounded-xl px-4" onClick={onLogout}>{t("退出登录")}</button>}
            {!forced && <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("取消")}</button>}
            <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || !currentPassword || !newPassword || !confirmPassword}>{busy ? t('保存中…') : t('确认修改')}</button>
          </div>
        </form>
      </section>
    </div>
  )
}

function Shell() {
  const session = useAdminStore((state) => state.session!)
  const logout = useAdminStore((state) => state.logout)
  const [navOpen, setNavOpen] = useState(false)
  const [pwdOpen, setPwdOpen] = useState(false)
  const [pwdDone, setPwdDone] = useState(false)
  const location = useLocation()

  return (
    <div className="min-h-dvh bg-[#f7f7f6] text-base-content lg:flex">
      {navOpen && <button type="button" className="fixed inset-0 z-30 bg-black/25 backdrop-blur-[2px] lg:hidden" onClick={() => setNavOpen(false)} aria-label={t("关闭导航")} />}
      <aside className={`fixed inset-y-0 left-0 z-40 flex w-[248px] shrink-0 flex-col border-r border-[#e8e6e3] bg-[#fbfbfa] transition-transform lg:sticky lg:top-0 lg:h-dvh lg:translate-x-0 ${navOpen ? 'translate-x-0' : '-translate-x-full'}`}>
        <div className="flex items-center justify-between px-5 pb-5 pt-6">
          <div className="flex items-center gap-3">
            <span className="grid size-10 shrink-0 place-items-center rounded-2xl bg-primary text-lg font-semibold text-primary-content shadow-sm">O</span>
            <span className="flex flex-col">
              <span className="text-[15px] font-semibold leading-tight tracking-tight">OpenBot</span>
              <span className="mt-0.5 text-xs text-base-content/50">{t("管理后台")}</span>
            </span>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm lg:hidden" onClick={() => setNavOpen(false)} aria-label={t("关闭导航")}><X size={18} /></button>
        </div>
        <nav className="flex-1 space-y-1 px-3 py-2" aria-label={t("后台导航")}>
          <p className="px-3 pb-2 pt-1 text-[11px] font-medium uppercase tracking-wider text-base-content/40">{t("管理")}</p>
          {navigation.map(({ to, label, icon: Icon, end }) => (
            <NavLink
              key={to}
              to={to}
              end={end}
              onClick={() => setNavOpen(false)}
              className={({ isActive }) => `group flex h-10 items-center gap-3 rounded-xl px-3 text-sm transition-all ${isActive ? 'bg-white font-semibold text-base-content shadow-[0_1px_2px_rgba(16,24,40,0.06)] ring-1 ring-[#e8e6e3]' : 'font-medium text-base-content/60 hover:bg-[#efeeec] hover:text-base-content'}`}
            >
              {({ isActive }) => (
                <>
                  <Icon size={17} strokeWidth={isActive ? 2 : 1.8} className={isActive ? 'text-primary' : 'text-base-content/45 group-hover:text-base-content/70'} />
                  {label}
                </>
              )}
            </NavLink>
          ))}
        </nav>
        <div className="border-t border-[#e8e6e3] p-3">
          <div className="flex items-center justify-between gap-2 rounded-xl px-3 py-2">
            <div className="flex min-w-0 items-center gap-2.5">
              <span className="grid size-8 shrink-0 place-items-center rounded-full bg-[#e8e4df] text-xs font-semibold text-[#6b5a4a]">
                {(session.username || 'A').slice(0, 2).toUpperCase()}
              </span>
              <div className="min-w-0">
                <div className="truncate text-sm font-medium leading-tight">{session.username}</div>
                <div className="mt-0.5 text-xs text-base-content/45">{t("管理员")}</div>
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-0.5">
              <LanguageToggle />
              <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50 hover:text-base-content" title={t("修改密码")} aria-label={t("修改密码")} onClick={() => setPwdOpen(true)}>
                <KeyRound size={15} strokeWidth={1.8} />
              </button>
              <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50 hover:text-error" title={t("退出登录")} aria-label={t("退出登录")} onClick={logout}>
                <LogOut size={16} strokeWidth={1.8} />
              </button>
            </div>
          </div>
        </div>
      </aside>
      <main className="min-w-0 flex-1">
        <div className="flex items-center gap-2.5 border-b border-[#e8e6e3] bg-[#fbfbfa] px-4 py-3 lg:hidden">
          <button type="button" className="btn btn-circle btn-ghost btn-sm" onClick={() => setNavOpen(true)} aria-label={t("打开导航")}><Menu size={20} /></button>
          <span className="text-sm font-semibold">{t("OpenBot 管理后台")}</span>
        </div>
        <div className="mx-auto w-full max-w-[1240px] px-5 py-7 sm:px-8 lg:px-12 lg:py-10">
          <Routes location={location}>
            <Route path="/" element={<Overview />} />
            <Route path="/users" element={<Users />} />
            <Route path="/users/:id" element={<UserDetail />} />
            <Route path="/llm" element={<LLMSettings />} />
            <Route path="/mcp" element={<MCPServices />} />
            <Route path="/apis" element={<APIGateway />} />
            <Route path="/skills" element={<Skills />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </div>
      </main>
      {pwdOpen && <ChangePasswordDialog token={session.token} onClose={() => setPwdOpen(false)} onChanged={() => { setPwdOpen(false); setPwdDone(true) }} />}
      {pwdDone && <MessageDialog kind="success" message={t("密码已修改，请重新登录。")} onClose={() => { setPwdDone(false); logout() }} />}
    </div>
  )
}

function ForcedPasswordChange({ token, onLogout }: { token: string; onLogout: () => void }) {
  const [done, setDone] = useState(false)
  return (
    <div className="min-h-dvh bg-[#f7f7f6]">
      {done
        ? <MessageDialog kind="success" message={t("密码已修改，请使用新密码重新登录。")} onClose={onLogout} />
        : <ChangePasswordDialog token={token} forced onClose={() => {}} onLogout={onLogout} onChanged={() => setDone(true)} />}
    </div>
  )
}

export default function AdminApp() {
  const session = useAdminStore((state) => state.session)
  const login = useAdminStore((state) => state.login)
  const logout = useAdminStore((state) => state.logout)
  useSessionEvents(adminSessionKey, useAdminStore.getState)
  if (!session) return <Login title={t("OpenBot 管理后台")} subtitle={t("登录后台管理工作区")} onLogin={login} />
  if (session.mustChangePassword) return <ForcedPasswordChange token={session.token} onLogout={logout} />
  return <Shell />
}
