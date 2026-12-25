import { t } from '../lib/i18n'
export default function TypingDots({ inline = false }: { inline?: boolean }) {
  return <span
    className={inline ? 'typing-dots typing-dots-inline' : 'typing-dots'}
    {...(inline ? { 'aria-hidden': true } : { role: 'status', 'aria-label': t('Bot 正在回复') })}
  ><span /><span /><span /></span>
}
