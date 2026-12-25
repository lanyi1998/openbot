import { t } from '../lib/i18n'
import { Check } from 'lucide-react'
import { useState } from 'react'
import type { Bot, GroupChat, GroupForm } from '../lib/types'
import BotAvatar from './BotAvatar'
import { Dialog } from './Dialogs'

interface GroupEditorProps {
  group?: GroupChat
  bots: Bot[]
  onSave: (form: GroupForm) => Promise<void>
  onClose: () => void
  onDelete?: () => Promise<void>
}

export default function GroupEditor({ group, bots, onSave, onClose, onDelete }: GroupEditorProps) {
  const [name, setName] = useState(group?.name ?? '')
  const [description, setDescription] = useState(group?.description ?? '')
  const [rules, setRules] = useState(group?.rules ?? '')
  const [selected, setSelected] = useState<string[]>(group?.members.map((member) => member.botId) ?? [])
  const [coordinator, setCoordinator] = useState(group?.coordinatorBotId ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const effectiveCoordinator = selected.includes(coordinator) ? coordinator : selected[0] ?? ''

  function toggleBot(id: string) {
    setSelected((current) => current.includes(id) ? current.filter((item) => item !== id) : [...current, id])
    setCoordinator((current) => current === id && selected.includes(id) ? '' : current)
  }

  async function perform(action: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    setError('')
    try { await action() }
    catch (err) { setError(err instanceof Error ? err.message : t('操作失败，请重试')) }
    finally { setBusy(false) }
  }

  async function submit() {
    const trimmed = name.trim()
    if (!trimmed) { setError(t('请填写群聊名称')); return }
    if (!selected.length) { setError(t('请至少选择一个 Bot 成员')); return }
    await perform(async () => {
      await onSave({ name: trimmed, description: description.trim(), rules: rules.trim(), coordinatorBotId: effectiveCoordinator, botIds: selected })
      onClose()
    })
  }

  return (
    <Dialog id="group-editor" title={group ? t('群聊设置') : t('新建群聊')} onClose={onClose}>
      <form onSubmit={(event) => { event.preventDefault(); void submit() }}>
        <label className="block mb-1.5 text-sm font-medium" htmlFor="group-name">{t("群聊名称")}</label>
        <input id="group-name" autoFocus required maxLength={100} className="input w-full rounded-xl border-base-300 shadow-none" value={name} placeholder={t("例如：内容策划小组")} onChange={(event) => setName(event.target.value)} />
        <label className="block mt-4 mb-1.5 text-sm font-medium" htmlFor="group-description">{t("简介")}</label>
        <textarea id="group-description" rows={2} maxLength={4000} className="textarea w-full rounded-xl border-base-300 shadow-none resize-none" value={description} placeholder={t("描述这个群聊负责什么")} onChange={(event) => setDescription(event.target.value)} />
        <label className="block mt-4 mb-1.5 text-sm font-medium" htmlFor="group-rules">{t("协作规则")}</label>
        <textarea id="group-rules" rows={3} maxLength={8000} className="textarea w-full rounded-xl border-base-300 shadow-none resize-none" value={rules} placeholder={t("例如：先由主持 Bot 拆解任务，成员完成后交给主持汇总")} onChange={(event) => setRules(event.target.value)} />
        <div className="mt-4 flex items-center justify-between">
          <p className="text-sm font-medium">{t("成员 Bot")}</p>
          <span className="text-xs text-base-content/50">{t("已选")} {selected.length} {t("个")}</span>
        </div>
        <div className="mt-2 max-h-52 space-y-1.5 overflow-y-auto rounded-xl border border-base-300 p-2">
          {bots.map((bot) => {
            const checked = selected.includes(bot.id)
            return (
              <button type="button" key={bot.id} className={`flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left transition ${checked ? 'bg-primary/10' : 'hover:bg-base-200'}`} onClick={() => toggleBot(bot.id)} aria-pressed={checked}>
                <BotAvatar bot={bot} size="sm" />
                <span className="min-w-0 flex-1"><span className="block truncate text-sm font-medium">{bot.name}</span>{bot.description && <span className="block truncate text-xs text-base-content/50">{bot.description}</span>}</span>
                <span className={`grid size-5 shrink-0 place-items-center rounded-md border ${checked ? 'border-primary bg-primary text-primary-content' : 'border-base-300'}`}>{checked && <Check size={13} strokeWidth={2.5} />}</span>
              </button>
            )
          })}
          {!bots.length && <p className="px-2 py-4 text-center text-sm text-base-content/50">{t("还没有可选择的 Bot")}</p>}
        </div>
        <label className="block mt-4 mb-1.5 text-sm font-medium" htmlFor="group-coordinator">{t("主持 Bot")}</label>
        <select id="group-coordinator" className="select w-full rounded-xl border-base-300 shadow-none" value={effectiveCoordinator} disabled={!selected.length} onChange={(event) => setCoordinator(event.target.value)}>
          {selected.map((id) => {
            const bot = bots.find((item) => item.id === id)
            return <option key={id} value={id}>{bot?.name ?? id}</option>
          })}
        </select>
        <p className="mt-1.5 text-xs leading-5 text-base-content/50">{t("主持 Bot 负责拆解任务并可委托其他成员协作；用户 @ 某个 Bot 时由被 @ 的 Bot 直接回复。")}</p>
        {error && <p role="alert" className="mt-4 text-sm text-error">{error}</p>}
        <div className="mt-6 flex justify-end gap-2">
          {group && onDelete && <button type="button" disabled={busy} className="btn btn-ghost rounded-xl text-error mr-auto" onClick={() => { if (window.confirm(t("删除群聊 {0}？群聊记录将一并删除。", group.name))) void perform(onDelete) }}>{t("删除群聊")}</button>}
          <button className="btn btn-ghost rounded-xl" type="button" onClick={onClose}>{t("取消")}</button>
          <button className="btn btn-primary rounded-xl" type="submit" disabled={busy || !name.trim() || !selected.length}>{busy ? t('处理中…') : group ? t('保存修改') : t('创建群聊')}</button>
        </div>
      </form>
    </Dialog>
  )
}
