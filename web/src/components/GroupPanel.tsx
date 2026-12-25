import { t } from '../lib/i18n'
import { X } from 'lucide-react'
import { useEffect } from 'react'
import type { GroupChat } from '../lib/types'
import GroupAvatar from './GroupAvatar'
import GroupFiles from './GroupFiles'
import RoutineSection from './RoutineSection'

interface GroupPanelProps {
  group: GroupChat
  onClose: () => void
}

export default function GroupPanel({ group, onClose }: GroupPanelProps) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <>
      <button className="fixed inset-0 z-30 bg-black/20" onClick={onClose} aria-label={t("关闭侧边栏")} />
      <aside className="fixed inset-y-0 right-0 z-40 flex w-[min(360px,90vw)] flex-col border-l border-base-300 bg-[#fbfbfb] shadow-2xl" aria-label={t("{0} 信息", group.name)}>
        <header className="flex items-center gap-2.5 border-b border-base-200 px-4 py-3">
          <GroupAvatar group={group} size="panel" />
          <h2 className="min-w-0 flex-1 truncate text-[15px] font-semibold">{group.name}</h2>
          <button type="button" className="btn btn-ghost btn-circle btn-sm text-base-content/55" onClick={onClose} title={t("关闭")} aria-label={t("关闭侧边栏")}><X size={20} /></button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-4">
          <RoutineSection target={{ type: 'group', id: group.id }} emptyTitle={t("暂无群聊定时任务")} />
          <GroupFiles group={group} />
        </div>
      </aside>
    </>
  )
}
