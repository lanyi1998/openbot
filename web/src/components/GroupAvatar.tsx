import { t } from '../lib/i18n'
import { botColors } from './BotAvatar'
import type { GroupChat } from '../lib/types'

function groupColor(name: string, id: string) {
  let hash = 0
  for (const char of `${name}:${id}`) {
    hash = (hash * 31 + (char.codePointAt(0) ?? 0)) >>> 0
  }
  return botColors[hash % botColors.length]
}

export default function GroupAvatar({ group, size = 'md' }: { group: Pick<GroupChat, 'id' | 'name'>; size?: 'sm' | 'md' | 'panel' }) {
  const first = (Array.from(group.name.trim())[0] ?? t('群')).toUpperCase()
  const palette = groupColor(group.name, group.id)
  const sizes = { sm: 'size-6 text-[11px]', md: 'size-9 text-[15px]', panel: 'size-8 text-[13px]' }
  return (
    <span className="avatar avatar-placeholder shrink-0" aria-hidden="true">
      <span className={`grid ${sizes[size]} place-items-center rounded-full font-semibold leading-none text-white`} style={{ backgroundColor: palette.background }}>{first}</span>
    </span>
  )
}
