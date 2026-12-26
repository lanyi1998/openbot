import { Globe } from 'lucide-react'
import { availableLocales, currentLocale, setLocale, t } from '../lib/i18n'

export default function LanguageToggle() {
  return (
    <label className="relative inline-flex size-8 shrink-0 items-center justify-center rounded-full text-base-content/50 hover:bg-base-content/5 hover:text-base-content focus-within:outline-2" title={t("切换语言")}>
      <Globe size={14} strokeWidth={1.8} className="shrink-0" />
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
