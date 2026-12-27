import { t } from '../lib/i18n'
import { api } from '../lib/api'
import type { GroupChat } from '../lib/types'
import { useChatStore } from '../store/chatStore'
import FileManager from './FileManager'

export default function GroupFiles({ group }: { group: GroupChat }) {
  const token = useChatStore((state) => state.session?.token)
  if (!token) return null
  const roots = [{ id: 'group', label: t('群共享文件'), root: `/workspace/groups/${group.id}`, description: t('群成员共享的文件夹，可读写') }]
  return <section className="mt-5 border-t border-base-200 pt-4" aria-label={t("群共享文件管理")}>
    <h3 className="mb-2.5 text-[13px] font-semibold text-base-content/65">{t("文件")}</h3>
    <FileManager
      roots={roots}
      load={(_scope, path) => api.groupFiles(token, group.id, path)}
      upload={(_scope, path, files, paths) => api.uploadGroupFiles(token, group.id, path, files, paths)}
      download={(_scope, path) => api.downloadGroupFile(token, group.id, path)}
      save={(_scope, path, content) => api.saveGroupFile(token, group.id, path, content)}
      remove={(_scope, path) => api.deleteGroupFile(token, group.id, path)}
      emptyLabel={() => t('群共享文件夹为空，可上传文件或文件夹')}
    />
  </section>
}
