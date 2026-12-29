import { t } from '../lib/i18n'
import { api } from '../lib/api'
import type { Bot } from '../lib/types'
import { useChatStore } from '../store/chatStore'
import FileManager from './FileManager'

const roots = [
  { id: 'deliverables', label: t('交付物'), root: '/workspace/deliverables', description: '' },
  { id: 'user-skills', label: t('用户技能'), root: '/skills/user', description: t('你的所有 Bot 均可使用') },
  { id: 'skills', label: t('私有技能'), root: '/skills/private', description: '' },
]

export default function BotFiles({ bot }: { bot: Bot }) {
  const token = useChatStore((state) => state.session?.token)
  if (!token) return null
  return <section className="mt-5 border-t border-base-200 pt-4" aria-label={t("Bot 文件管理")}>
    <h3 className="mb-2.5 text-[13px] font-semibold text-base-content/65">{t("文件")}</h3>
    <FileManager
    roots={roots}
    load={(scope, path) => api.botFiles(token, bot.id, scope, path)}
    upload={(scope, path, files, paths) => api.uploadBotFiles(token, bot.id, scope, path, files, paths)}
    download={(scope, path) => api.downloadBotFile(token, bot.id, scope, path)}
    save={(scope, path, content) => api.saveBotFile(token, bot.id, scope, path, content)}
    remove={(scope, path) => api.deleteBotFile(token, bot.id, scope, path)}
    emptyLabel={(scope) => {
      if (scope === 'user-skills') return t('还没有用户技能，可上传技能文件夹')
      return scope === 'skills' ? t('还没有私有技能，可上传技能文件夹') : t('还没有交付物')
    }}
  />
  </section>
}
