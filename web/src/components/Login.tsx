import { t } from '../lib/i18n'
import { useState } from 'react'
import LanguageToggle from './LanguageToggle'

export default function Login({ onLogin, showRemember = true, title = 'OpenBot', subtitle = t('登录你的 AI 工作区') }: { onLogin: (login: string, password: string, remember: boolean) => Promise<void>; showRemember?: boolean; title?: string; subtitle?: string }) {
  const [login, setLogin] = useState('')
  const [password, setPassword] = useState('')
  const [remember, setRemember] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await onLogin(login.trim(), password, remember)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('登录失败，请稍后重试'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="min-h-dvh grid place-items-center bg-[#f5f5f5] p-5">
      <section className="w-full max-w-[370px] rounded-[24px] bg-base-100 border border-base-300 p-8 shadow-sm">
        <div className="mb-8">
          <div className="grid size-12 place-items-center rounded-2xl bg-primary text-primary-content font-semibold text-xl mb-5">O</div>
          <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
          <p className="mt-2 text-sm text-base-content/60">{subtitle}</p>
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-4">
          <label className="block">
            <span className="block mb-1.5 text-sm font-medium">{t("账号")}</span>
            <input autoFocus name="username" autoComplete="username" required value={login} onChange={(event) => setLogin(event.target.value)} className="input w-full rounded-xl border-base-300 shadow-none" placeholder={t("请输入账号")} />
          </label>
          <label className="block">
            <span className="block mb-1.5 text-sm font-medium">{t("密码")}</span>
            <input type="password" name="password" autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.target.value)} className="input w-full rounded-xl border-base-300 shadow-none" placeholder={t("请输入密码")} />
          </label>
          {showRemember && (
            <label className="flex items-center gap-2 text-sm cursor-pointer">
              <input type="checkbox" name="remember" className="checkbox checkbox-sm checkbox-primary" checked={remember} onChange={(event) => setRemember(event.target.checked)} disabled={busy} />
              {t('记住登录状态')}
            </label>
          )}
          {error && <p className="text-sm text-error" role="alert">{error}</p>}
          <button type="submit" className="btn btn-primary rounded-xl mt-2" disabled={busy || !login.trim() || !password}>{busy ? t('登录中…') : t('登录')}</button>
        </form>
        <div className="mt-6 flex justify-end border-t border-base-300/70 pt-4">
          <LanguageToggle />
        </div>
      </section>
    </main>
  )
}
