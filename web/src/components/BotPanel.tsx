import { t } from '../lib/i18n'
import { Settings2, X } from 'lucide-react'
import { useEffect } from 'react'
import type { Bot } from '../lib/types'
import { useChatStore } from '../store/chatStore'
import BotAvatar from './BotAvatar'
import BotChannels from './BotChannels'
import BotFiles from './BotFiles'
import RoutineSection from './RoutineSection'

interface BotPanelProps {
  bot: Bot
  onClose: () => void
  onSettings: () => void
}

export default function BotPanel({ bot, onClose, onSettings }: BotPanelProps) {
  const token = useChatStore((state) => state.session?.token)

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <>
      <button className="fixed inset-0 z-30 bg-black/20" onClick={onClose} aria-label={t("关闭侧边栏")} />
      <aside className="fixed inset-y-0 right-0 z-40 flex w-[min(360px,90vw)] flex-col border-l border-base-300 bg-[#fbfbfb] shadow-2xl" aria-label={t("{0} 信息", bot.name)}>
        <header className="flex items-center gap-2.5 border-b border-base-200 px-4 py-3">
          <BotAvatar bot={bot} size="sm" />
          <h2 className="min-w-0 flex-1 truncate text-[15px] font-semibold">{bot.name}</h2>
          <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={onSettings} title={t("Bot 设置")} aria-label={t("Bot 设置")}><Settings2 size={18} /></button>
          <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={onClose} title={t("关闭")} aria-label={t("关闭侧边栏")}><X size={20} /></button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-4">
          <RoutineSection target={{ type: 'bot', id: bot.id }} emptyHint={t("在对话中让 Bot 创建定时任务，或点击“新建”添加")} />
          {token && <BotChannels key={bot.id} token={token} botId={bot.id} />}
          <BotFiles bot={bot} />
        </div>
      </aside>
    </>
  )
}
