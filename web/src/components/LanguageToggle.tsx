import { ChevronDown, Globe } from 'lucide-react'
import { availableLocales, currentLocale, setLocale } from '../lib/i18n'

export default function LanguageToggle({ className = '' }: { className?: string }) {
  return (
    <label className={`relative inline-flex h-8 items-center gap-1.5 rounded-xl border border-base-300 bg-base-100 pl-2 pr-7 text-base-content/65 ${className}`}>
      <Globe size={14} strokeWidth={1.8} className="shrink-0" />
      <select
        className="h-full min-h-0 w-auto min-w-0 flex-1 cursor-pointer appearance-none border-0 bg-transparent py-0 pl-0 pr-0 text-xs font-medium shadow-none outline-none"
        style={{ backgroundImage: 'none' }}
        value={currentLocale()}
        aria-label="Language"
        onChange={(event) => setLocale(event.target.value)}
      >
        {availableLocales().map(({ code, label }) => <option key={code} value={code}>{label}</option>)}
      </select>
      <ChevronDown size={12} strokeWidth={2} className="pointer-events-none absolute right-2 text-base-content/45" />
    </label>
  )
}
