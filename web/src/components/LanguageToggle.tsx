import { Globe } from 'lucide-react'
import { availableLocales, currentLocale, setLocale, t } from '../lib/i18n'

export default function LanguageToggle({ sidebar = false }: { sidebar?: boolean }) {
  const style = sidebar
    ? 'btn btn-circle sidebar-action'
    : 'inline-flex size-8 items-center justify-center rounded-full text-base-content/50 hover:bg-base-content/5 hover:text-base-content'
  return (
    <label className={`relative shrink-0 focus-within:outline-2 ${style}`} title={t("切换语言")}>
      <Globe size={sidebar ? 18 : 14} strokeWidth={sidebar ? 1.9 : 1.8} className="shrink-0" />
      <select
        className="absolute inset-0 size-full cursor-pointer opacity-0"
        value={currentLocale()}
        aria-label={t("切换语言")}
        onChange={(event) => setLocale(event.target.value)}
      >
        {availableLocales().map(({ code, label }) => <option key={code} value={code}>{label}</option>)}
      </select>
    </label>
  )
}
