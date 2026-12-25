import { t } from '../lib/i18n'
import type { Bot, BotColor } from '../lib/types'

export const botColors: { value: BotColor; label: string; background: string; foreground: string; accent: string }[] = [
  { value: 'amber', label: t('焦糖棕'), background: '#a76534', foreground: '#ffffff', accent: '#92582f' },
  { value: 'violet', label: t('紫罗兰'), background: '#8744fa', foreground: '#ffffff', accent: '#7140cc' },
  { value: 'slate', label: t('石墨'), background: '#000000', foreground: '#ffffff', accent: '#242424' },
  { value: 'orange', label: t('亮橙'), background: '#ff5100', foreground: '#ffffff', accent: '#cb4b11' },
  { value: 'gray', label: t('浅灰'), background: '#969696', foreground: '#ffffff', accent: '#727272' },
  { value: 'rose', label: t('玫瑰'), background: '#ff0044', foreground: '#ffffff', accent: '#d71845' },
  { value: 'green', label: t('青绿'), background: '#00c66a', foreground: '#ffffff', accent: '#079c55' },
  { value: 'gold', label: t('金橙'), background: '#ff8b00', foreground: '#ffffff', accent: '#ca750e' },
  { value: 'blue', label: t('海蓝'), background: '#498de3', foreground: '#ffffff', accent: '#3b70aa' },
  { value: 'teal', label: t('松石绿'), background: '#4b9699', foreground: '#ffffff', accent: '#347579' },
]

export function getBotPalette(color: BotColor) {
  return botColors.find(({ value }) => value === color) ?? botColors[0]
}

const qqIconPattern = /^qq-(animal-\d{2}|boy-\d{2}|girl-\d{2})$/

export const defaultBotAvatar = 'qq-animal-01'

export function isQqAvatarIcon(icon: string) {
  return qqIconPattern.test(icon)
}

export function resolveBotAvatarIcon(icon?: string) {
  return icon && isQqAvatarIcon(icon) ? icon : defaultBotAvatar
}

export function qqAvatarUrl(icon: string) {
  return `/avatars/qq/${icon.replace(/^qq-/, '')}.jpg`
}

export const qqAvatars = [
  { value: 'animal', count: 37 },
  { value: 'boy', count: 29 },
  { value: 'girl', count: 26 },
].flatMap((group) => Array.from({ length: group.count }, (_, index) => `qq-${group.value}-${String(index + 1).padStart(2, '0')}`))

export default function BotAvatar({ bot, size = 'md' }: { bot: Pick<Bot, 'color' | 'icon'>; size?: 'sm' | 'md' | 'lg' }) {
  const sizes = { sm: 'size-6', md: 'size-9', lg: 'size-[68px]' }
  return (
    <span className="avatar shrink-0" aria-hidden="true">
      <img src={qqAvatarUrl(resolveBotAvatarIcon(bot.icon))} alt="" draggable={false} className={`${sizes[size]} rounded-full bg-base-200 object-cover`} />
    </span>
  )
}
