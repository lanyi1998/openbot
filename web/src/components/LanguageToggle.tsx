import { Globe } from 'lucide-react'
import { availableLocales, currentLocale, setLocale } from '../lib/i18n'

export default function LanguageToggle({ className = '' }: { className?: string }) {
  return (
    <label className={`inline-flex items-center gap-1.5 rounded-xl border border-base-300 bg-base-100 px-2 text-base-content/65 ${className}`}>
      <Globe size={14} strokeWidth={1.8} className="shrink-0" />
      <select
        className="select select-ghost h-8 min-h-0 w-auto border-0 bg-transparent py-0 pl-0 pr-5 text-xs font-medium shadow-none focus:outline-none"
        value={currentLocale()}
        aria-label="Language"
        onChange={(event) => setLocale(event.target.value)}
      >
        {availableLocales().map(({ code, label }) => <option key={code} value={code}>{label}</option>)}
      </select>
    </label>
  )
}
