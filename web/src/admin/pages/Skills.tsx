import { listSeparator, t } from '../../lib/i18n'
import { useEffect, useState } from 'react'
import MarkdownContent from '../../components/MarkdownContent'
import { Eye, Pencil, Plus, Sparkles, Trash2, Upload, X } from 'lucide-react'
import { adminApi, type GatewayAPI } from '../api'
import { useAdminStore } from '../store'
import type { AdminSkill } from '../types'
import { Alert, CardHeader, EmptyState, LoadingState, MessageDialog, PageHeader, Panel, Switch, SwitchField, formatDateTime, useAdminLoad } from '../ui'

function SkillPreviewDialog({ token, name, onClose }: { token: string; name: string; onClose: () => void }) {
  const [content, setContent] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    adminApi.skillGet(token, name).then((data) => {
      if (active) setContent(data.content)
    }).catch((err) => {
      if (active) setError(err instanceof Error ? err.message : t('读取 Skill 失败'))
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token, name])

  return (
    <div className="fixed inset-0 z-50 grid place-items-center overflow-y-auto bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="my-auto w-full max-w-3xl rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Sparkles size={18} /></span>
            <div>
              <h2 className="text-base font-semibold">{t('预览 Skill')}</h2>
              <p className="mt-0.5 break-all font-mono text-sm text-base-content/55">{name}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
        </div>
        <div className="max-h-[70vh] overflow-y-auto px-6 py-5">
          {loading ? <LoadingState /> : error ? <Alert>{error}</Alert> : <MarkdownContent content={content} />}
        </div>
        <div className="flex justify-end gap-2 border-t border-base-300/70 px-6 py-4">
          <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("关闭")}</button>
        </div>
      </section>
    </div>
  )
}

function SkillDialog({ token, skillName, initial, onClose, onSaved }: { token: string; skillName?: string; initial?: { name: string; content: string }; onClose: () => void; onSaved: (message: string) => void }) {
  const editing = !!skillName
  const [name, setName] = useState(skillName ?? initial?.name ?? '')
  const [content, setContent] = useState(initial?.content ?? '')
  const [loading, setLoading] = useState(editing && !initial)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!skillName) return
    let active = true
    adminApi.skillGet(token, skillName).then((data) => {
      if (active) setContent(data.content)
    }).catch((err) => {
      if (active) setError(err instanceof Error ? err.message : t('读取 Skill 失败'))
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token, skillName])

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await adminApi.skillSave(token, name.trim(), content)
      onSaved(editing ? t('Skill 已保存。') : t('Skill 已创建。'))
    } catch (err) {
      setError(err instanceof Error ? err.message : t('保存 Skill 失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 grid place-items-center overflow-y-auto bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="my-auto w-full max-w-3xl rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Sparkles size={18} /></span>
            <div>
              <h2 className="text-base font-semibold">{editing ? t('编辑 Skill') : t('添加 Skill')}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{t("SKILL.md 内容（Markdown），保存后 Bot 在下一次运行自动发现")}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t("Skill 名称")}</span>
            <input required value={name} disabled={editing} maxLength={64} pattern="[A-Za-z0-9][A-Za-z0-9_-]*" onChange={(event) => setName(event.target.value)} placeholder={t("例如 weekly-report")} className="input h-10 w-full rounded-xl border-base-300 font-mono shadow-none disabled:bg-base-200/60" />
            <span className="mt-1.5 block text-xs text-base-content/45">{t("仅支持字母、数字、下划线和连字符，作为共享目录下的文件夹名")}</span>
          </label>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">SKILL.md</span>
            {loading ? (
              <div className="flex items-center justify-center gap-2 rounded-xl border border-base-300 py-16 text-sm text-base-content/50"><span className="loading loading-spinner loading-sm" />{t("加载中…")}</div>
            ) : (
              <textarea
                required
                value={content}
                onChange={(event) => setContent(event.target.value)}
                rows={16}
                placeholder={t('---\nname: my-skill\ndescription: 一句话说明用途\n---\n\n# My Skill\n\n使用说明…')}
                className="textarea w-full rounded-xl border-base-300 font-mono text-xs leading-relaxed shadow-none"
              />
            )}
          </label>
          {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
          <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || loading || !name.trim() || !content.trim()}>{busy ? t('保存中…') : editing ? t('保存 Skill') : t('添加 Skill')}</button>
          </div>
        </form>
      </section>
    </div>
  )
}

export function GenerateSkillDialog({ token, gateway, onClose, onGenerated }: { token: string; gateway?: GatewayAPI; onClose: () => void; onGenerated: (data: { name: string; content: string }) => void }) {
  const [name, setName] = useState('')
  const [prompt, setPrompt] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    if (prompt.trim().length < 5) { setError(t('请填写至少 5 个字的 Skill 需求描述')); return }
    setBusy(true)
    setError('')
    try {
      const data = await adminApi.skillGenerate(token, prompt.trim(), name.trim(), gateway?.id)
      onGenerated({ name: data.name || name.trim(), content: data.content })
    } catch (err) {
      setError(err instanceof Error ? err.message : t('AI 生成失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 grid place-items-center overflow-y-auto bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="my-auto w-full max-w-xl rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Sparkles size={18} /></span>
            <div>
              <h2 className="text-base font-semibold">{gateway ? t("生成 Skill") : t("AI 生成 Skill")}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{gateway ? t("生成后自动保存到公用 Skill，所有 Bot 均可使用。") : t("使用 LLM 网关当前默认模型生成 SKILL.md，可再编辑后保存")}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" disabled={busy} onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
          {gateway && <div className="rounded-xl border border-base-300/70 bg-base-200/30 px-4 py-3">
            <div className="mb-1 text-xs text-base-content/55">{gateway.name}</div>
            <div className="break-all font-mono text-sm">{gateway.endpoint}</div>
          </div>}
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t("Skill 名称")} <span className="font-normal text-base-content/40">{t("可选")}</span></span>
            <input value={name} maxLength={64} onChange={(event) => setName(event.target.value)} placeholder={t("例如 weekly-report，留空则让 AI 生成")} className="input h-10 w-full rounded-xl border-base-300 font-mono shadow-none" />
          </label>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{gateway ? t("API 和用途") : t("需求描述")}</span>
            <textarea
              required
              rows={6}
              value={prompt}
              onChange={(event) => setPrompt(event.target.value)}
              placeholder={gateway ? t("例如 GET /v1/search?q=关键词，使用 X-API-Key 认证，按关键词搜索文章并返回标题和链接。请省略真实密钥。") : t("描述这个 Skill 要解决什么问题、适用场景、执行步骤、输出格式等，例如：生成一个周报汇总 Skill，读取工作区本周完成的任务并输出 Markdown 周报")}
              className="textarea w-full rounded-xl border-base-300 text-sm leading-relaxed shadow-none"
            />
            <span className="mt-1.5 block text-xs text-base-content/45">{t("5–4000 字，生成过程可能需要几十秒")}</span>
          </label>
          {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
          <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" disabled={busy} onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || !prompt.trim()}>
              <Sparkles size={15} />{busy ? t('AI 生成中…') : t('生成 Skill')}
            </button>
          </div>
        </form>
      </section>
    </div>
  )
}

function UploadSkillDialog({ token, onClose, onUploaded }: { token: string; onClose: () => void; onUploaded: (names: string[]) => void }) {
  const [file, setFile] = useState<File | null>(null)
  const [name, setName] = useState('')
  const [overwrite, setOverwrite] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !file) return
    setBusy(true)
    setError('')
    try {
      const data = await adminApi.skillUpload(token, file, name.trim(), overwrite)
      onUploaded(data.skills)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('导入 Skill 失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 grid place-items-center overflow-y-auto bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="my-auto w-full max-w-xl rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Upload size={18} /></span>
            <div>
              <h2 className="text-base font-semibold">{t("上传 Skill 压缩包")}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{t("导入 ZIP 压缩包到共享 Skill 目录")}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t("ZIP 压缩包")}</span>
            <input type="file" accept=".zip,application/zip" required onChange={(event) => { setFile(event.target.files?.[0] ?? null); setError('') }} className="file-input h-10 w-full rounded-xl border-base-300 text-sm shadow-none" />
            <span className="mt-1.5 block text-xs text-base-content/45">{t("可包含一个或多个 Skill 目录（每个目录内含 SKILL.md）；压缩包根目录直接包含 SKILL.md 时请在下方填写 Skill 名称")}</span>
          </label>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t("Skill 名称")} <span className="font-normal text-base-content/40">{t("压缩包根目录为 SKILL.md 时使用")}</span></span>
            <input value={name} maxLength={64} onChange={(event) => setName(event.target.value)} placeholder={t("留空则使用压缩包文件名")} className="input h-10 w-full rounded-xl border-base-300 font-mono shadow-none" />
          </label>
          <SwitchField title={t("覆盖同名 Skill")} description={t("关闭时遇到同名 Skill 会提示冲突，不修改现有内容")} active={overwrite} onToggle={() => setOverwrite(!overwrite)} />
          <p className="text-xs text-base-content/45">{t("限制：ZIP 不超过 32MB，解压后不超过 64MB，最多 500 个文件；不允许符号链接、隐藏文件或包含 .. 的路径。")}</p>
          {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
          <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || !file}>{busy ? t('上传中…') : t('上传并导入')}</button>
          </div>
        </form>
      </section>
    </div>
  )
}

export default function Skills() {
  const token = useAdminStore((state) => state.session!.token)
  const { data, loading, error, setError, reload } = useAdminLoad(() => adminApi.skillList(token), [token])
  const [dialog, setDialog] = useState<{ skillName?: string; initial?: { name: string; content: string } } | null>(null)
  const [uploading, setUploading] = useState(false)
  const [generating, setGenerating] = useState(false)
  const [message, setMessage] = useState<{ kind: 'success' | 'error'; message: string } | null>(null)
  const [preview, setPreview] = useState<string | null>(null)
  const [busyName, setBusyName] = useState<string | null>(null)

  async function toggleSkill(skill: AdminSkill, enabled: boolean) {
    if (busyName) return
    setBusyName(skill.name)
    setError('')
    try {
      await adminApi.skillSetEnabled(token, skill.name, enabled)
      await reload()
    } catch (err) {
      setMessage({ kind: 'error', message: err instanceof Error ? err.message : t('切换 Skill 状态失败') })
    } finally {
      setBusyName(null)
    }
  }

  async function removeSkill(skill: AdminSkill) {
    if (busyName) return
    if (!window.confirm(t("确认删除共享 Skill「{0}」？删除后 Bot 将无法再读取该 Skill。", skill.name))) return
    setBusyName(skill.name)
    setError('')
    try {
      await adminApi.skillDelete(token, skill.name)
      setMessage({ kind: 'success', message: t('Skill 已删除。') })
      await reload()
    } catch (err) {
      setMessage({ kind: 'error', message: err instanceof Error ? err.message : t('删除 Skill 失败') })
    } finally {
      setBusyName(null)
    }
  }

  return (
    <>
      <PageHeader
        title="Skills"
        description={t("管理 Bot 共享的 Skill 目录，内容保存为各 Skill 下的 SKILL.md")}
        actions={
          <>
            <button type="button" className="btn h-9 rounded-xl border-base-300 bg-base-100 px-4 font-medium shadow-none hover:bg-base-200" onClick={() => setGenerating(true)}><Sparkles size={15} />{t("AI 生成")}</button>
            <button type="button" className="btn h-9 rounded-xl border-base-300 bg-base-100 px-4 font-medium shadow-none hover:bg-base-200" onClick={() => setUploading(true)}><Upload size={15} />{t("上传压缩包")}</button>
            <button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" onClick={() => setDialog({})}><Plus size={15} />{t("添加 Skill")}</button>
          </>
        }
      />
      <Alert>{error}</Alert>
      <Panel>
        <CardHeader
          title={t("共享 Skill 列表")}
          extra={<span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{data?.length ?? 0} {t("个 Skill")}</span>}
        />
        {loading && !data ? <LoadingState /> : !data?.length ? (
          <EmptyState icon={<Sparkles size={28} />}>{t("暂无共享 Skill，点击右上角“添加 Skill”创建")}</EmptyState>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="whitespace-nowrap border-y border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="py-3 pl-6 pr-4">{t("名称")}</th>
                  <th scope="col" className="px-4 py-3">{t("描述")}</th>
                  <th scope="col" className="w-28 px-4 py-3">{t("状态")}</th>
                  <th scope="col" className="px-4 py-3">{t("更新时间")}</th>
                  <th scope="col" className="py-3 pl-4 pr-6 text-right">{t("操作")}</th>
                </tr>
              </thead>
              <tbody>
                {data.map((skill) => (
                  <tr key={skill.name} className="transition-colors hover:bg-base-200/30">
                    <td className="whitespace-nowrap py-4 pl-6 pr-4">
                      <div className="flex items-center gap-3">
                        <span className={`grid size-9 shrink-0 place-items-center rounded-xl ${skill.enabled ? 'bg-[#f4e9dc] text-[#8a5a36]' : 'bg-base-200 text-base-content/40'}`}><Sparkles size={16} strokeWidth={1.8} /></span>
                        <span className={`font-mono text-[13px] font-medium ${skill.enabled ? '' : 'text-base-content/50'}`}>{skill.name}</span>
                      </div>
                    </td>
                    <td className="max-w-[420px] py-4 pr-4 text-base-content/65">
                      <div className="line-clamp-2 whitespace-normal">{skill.description || '—'}</div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-4">
                      <Switch active={skill.enabled} disabled={busyName !== null} label={skill.enabled ? t('停用 Skill') : t('启用 Skill')} onToggle={() => void toggleSkill(skill, !skill.enabled)} />
                    </td>
                    <td className="whitespace-nowrap px-4 py-4 tabular-nums text-base-content/60">{formatDateTime(skill.updatedAt)}</td>
                    <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                      <div className="flex items-center justify-end gap-1">
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("预览 Skill")} aria-label={t("预览 Skill")} onClick={() => setPreview(skill.name)}>
                          <Eye size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("编辑 Skill")} aria-label={t("编辑 Skill")} onClick={() => setDialog({ skillName: skill.name })}>
                          <Pencil size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" title={t("删除 Skill")} aria-label={t("删除 Skill")} disabled={busyName !== null} onClick={() => void removeSkill(skill)}>
                          <Trash2 size={15} />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
      {dialog && (
        <SkillDialog
          token={token}
          skillName={dialog.skillName}
          initial={dialog.initial}
          onClose={() => setDialog(null)}
          onSaved={(text) => { setDialog(null); setMessage({ kind: 'success', message: text }); void reload() }}
        />
      )}
      {generating && (
        <GenerateSkillDialog
          token={token}
          onClose={() => setGenerating(false)}
          onGenerated={(data) => { setGenerating(false); setDialog({ initial: data }) }}
        />
      )}
      {uploading && (
        <UploadSkillDialog
          token={token}
          onClose={() => setUploading(false)}
          onUploaded={(names) => {
            setUploading(false)
            setMessage({ kind: 'success', message: t("已导入 {0} 个 Skill：{1}", names.length, names.join(listSeparator())) })
            void reload()
          }}
        />
      )}
      {message && <MessageDialog kind={message.kind} message={message.message} onClose={() => setMessage(null)} />}
      {preview && <SkillPreviewDialog token={token} name={preview} onClose={() => setPreview(null)} />}
    </>
  )
}
