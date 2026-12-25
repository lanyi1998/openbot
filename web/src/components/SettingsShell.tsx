import { t } from '../lib/i18n'
import { useEffect } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import LanguageToggle from './LanguageToggle'

export default function SettingsShell({ title, description, actions, children }: { title: string; description?: string; actions?: ReactNode; children: ReactNode }) {
  useEffect(() => {
    document.body.classList.add('admin-body')
    return () => document.body.classList.remove('admin-body')
  }, [])
  return (
    <main className="min-h-dvh bg-[#f7f7f6] text-base-content">
      <div className="mx-auto w-full max-w-[980px] px-5 py-7 sm:px-8 lg:py-10">
        <Link to="/" className="inline-flex items-center gap-1.5 text-sm font-medium text-base-content/55 transition-colors hover:text-base-content">
          <ArrowLeft size={15} />{t("返回聊天")}</Link>
        <header className="mb-8 mt-4 flex flex-wrap items-end justify-between gap-4">
          <div>
            <h1 className="text-[26px] font-semibold leading-tight tracking-tight">{title}</h1>
            {description && <p className="mt-1.5 text-sm text-base-content/55">{description}</p>}
          </div>
          <div className="flex items-center gap-2"><LanguageToggle />{actions}</div>
        </header>
        {children}
      </div>
    </main>
  )
}
