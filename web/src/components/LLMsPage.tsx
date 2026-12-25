import { t } from '../lib/i18n'
import { useEffect, useState } from 'react'
import { AlertTriangle, Check, CheckCircle2, Cpu, Pencil, PlugZap, Plus, RefreshCw, Search, Trash2, X } from 'lucide-react'
import { api } from '../lib/api'
import type { LLMInput, UserLLM } from '../lib/types'
import { useChatStore } from '../store/chatStore'
import Login from './Login'
import SettingsShell from './SettingsShell'

interface EditableLLM {
  key: string
  id?: string
  name: string
  apiFormat: string
  baseUrl: string
  model: string
  apiKey: string
  hasKey: boolean
  savedBaseUrl: string
  savedFormat: string
}

function newEntry(): EditableLLM {
  return { key: `new-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`, name: '', apiFormat: 'openai', baseUrl: '', model: '', apiKey: '', hasKey: false, savedBaseUrl: '', savedFormat: 'openai' }
}

function editableFrom(items: UserLLM[]): EditableLLM[] {
  return items.map((item) => {
    const format = item.apiFormat === 'anthropic' ? 'anthropic' : 'openai'
    return { key: item.id, id: item.id, name: item.name, apiFormat: format, baseUrl: item.baseUrl, model: item.model, apiKey: '', hasKey: item.hasKey, savedBaseUrl: item.baseUrl, savedFormat: format }
  })
}

function ResultDialog({ kind, title, message, onClose }: { kind: 'success' | 'error'; title: string; message: string; onClose: () => void }) {
  const Icon = kind === 'success' ? CheckCircle2 : AlertTriangle
  return (
    <div className="fixed inset-0 z-[60] grid place-items-center bg-black/30 p-4 backdrop-blur-[2px]" role="dialog" aria-modal="true">
      <section className="w-full max-w-md rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start gap-3.5 px-6 py-6">
          <span className={`grid size-10 shrink-0 place-items-center rounded-xl ${kind === 'success' ? 'bg-success/10 text-success' : 'bg-error/10 text-error'}`}><Icon size={19} strokeWidth={1.9} /></span>
          <div className="min-w-0 flex-1">
            <h2 className="text-base font-semibold">{title}</h2>
            <p className="mt-2 break-words text-sm leading-relaxed text-base-content/65">{message}</p>
          </div>
        </div>
        <div className="flex justify-end border-t border-base-300/70 px-6 py-4">
          <button type="button" className="btn btn-primary h-9 rounded-xl px-5" onClick={onClose}>{t("知道了")}</button>
        </div>
      </section>
    </div>
  )
}

function LLMDialog({ token, initial, isNew, onClose, onSave }: {
  token: string
  initial: EditableLLM
  isNew: boolean
  onClose: () => void
  onSave: (item: EditableLLM) => Promise<void>
}) {
  const [form, setForm] = useState<EditableLLM>(initial)
  const [busy, setBusy] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<{ kind: 'success' | 'error'; title: string; message: string } | null>(null)
  const [options, setOptions] = useState<string[]>([])
  const [optionQuery, setOptionQuery] = useState('')
  const [fetching, setFetching] = useState(false)
  const [fetchError, setFetchError] = useState('')

  useEffect(() => {
    setOptions([])
    setOptionQuery('')
    setFetchError('')
  }, [form.baseUrl, form.apiFormat])

  function update(patch: Partial<EditableLLM>) {
    setForm((current) => ({ ...current, ...patch }))
    setError('')
  }

  function normalized(): EditableLLM | null {
    const baseUrl = form.baseUrl.trim()
    const model = form.model.trim()
    const apiKey = form.apiKey.trim()
    if (!baseUrl || !model) { setError(t('请填写 LLM 的 API 端点和模型名称')); return null }
    if (!apiKey && !(form.hasKey && form.savedBaseUrl === baseUrl && form.savedFormat === form.apiFormat)) {
      setError(t('请填写 LLM 的 API Key'))
      return null
    }
    return { ...form, name: form.name.trim() || model, baseUrl, model, apiKey }
  }

  async function fetchModels() {
    if (fetching) return
    if (!form.baseUrl.trim()) { setFetchError(t('请先填写 API 端点')); return }
    setFetching(true)
    setFetchError('')
    try {
      const data = await api.profileLLMModels(token, { id: form.id, name: form.name, apiFormat: form.apiFormat, baseUrl: form.baseUrl.trim(), model: form.model, apiKey: form.apiKey })
      if (!data.ok) {
        setOptions([])
        setFetchError(data.message || t('获取模型列表失败'))
        return
      }
      setOptions(data.models)
      if (!data.models.length) setFetchError(t('该端点没有返回可用模型'))
      else if (!form.model && data.models.length === 1) update({ model: data.models[0] })
    } catch (err) {
      setOptions([])
      setFetchError(err instanceof Error ? err.message : t('获取模型列表失败'))
    } finally {
      setFetching(false)
    }
  }

  async function test() {
    if (busy || testing) return
    const item = normalized()
    if (!item) return
    setTesting(true)
    try {
      const data = await api.testProfileLLM(token, { id: item.id, apiFormat: item.apiFormat, baseUrl: item.baseUrl, model: item.model, apiKey: item.apiKey })
      setResult({ kind: data.ok ? 'success' : 'error', title: data.ok ? t('连接测试成功') : t('连接测试失败'), message: `「${item.name}」${data.message}` })
    } catch (err) {
      setResult({ kind: 'error', title: t('连接测试失败'), message: `「${item.name}」${err instanceof Error ? err.message : t('连接测试失败')}` })
    } finally {
      setTesting(false)
    }
  }

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || testing) return
    const item = normalized()
    if (!item) return
    setBusy(true)
    setError('')
    try {
      await onSave(item)
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('保存失败，请重试'))
    } finally {
      setBusy(false)
    }
  }

  const filteredOptions = options.filter((item) => item.toLowerCase().includes(optionQuery.trim().toLowerCase()))

  return (
    <>
      <div className="fixed inset-0 z-50 grid place-items-center overflow-y-auto bg-black/30 p-4 backdrop-blur-[2px]">
        <section className="my-auto w-full max-w-2xl rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
          <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
            <div className="flex items-center gap-3">
              <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Cpu size={18} /></span>
              <div>
                <h2 className="text-base font-semibold">{isNew ? t('添加 LLM') : t('编辑 LLM')}</h2>
                <p className="mt-0.5 text-sm text-base-content/55">{isNew ? t('添加自定义模型端点，密钥加密保存在服务端') : t('修改模型端点配置，密钥留空则保留原值')}</p>
              </div>
            </div>
            <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
          </div>
          <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
            <div className="grid gap-5 sm:grid-cols-2">
              <label className="block">
                <span className="mb-1.5 block text-sm font-medium">{t("名称")}</span>
                <input required maxLength={100} value={form.name} disabled={busy || testing} onChange={(event) => update({ name: event.target.value })} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={t("例如：我的 OpenAI")} />
              </label>
              <label className="block">
                <span className="mb-1.5 block text-sm font-medium">{t("API 格式")}</span>
                <select value={form.apiFormat} disabled={busy || testing} onChange={(event) => update({ apiFormat: event.target.value })} className="select h-10 w-full rounded-xl border-base-300 shadow-none">
                  <option value="openai">{t("OpenAI 兼容（Chat Completions）")}</option>
                  <option value="anthropic">Anthropic（Messages API）</option>
                </select>
              </label>
            </div>
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("API 地址")}</span>
              <input type="url" required value={form.baseUrl} disabled={busy || testing} onChange={(event) => update({ baseUrl: event.target.value })} placeholder={form.apiFormat === 'anthropic' ? 'https://api.anthropic.com' : 'https://api.openai.com/v1'} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
            </label>
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">API Key</span>
              <input type="password" autoComplete="new-password" maxLength={8192} value={form.apiKey} disabled={busy || testing} onChange={(event) => update({ apiKey: event.target.value })} placeholder={form.hasKey && form.savedBaseUrl === form.baseUrl.trim() && form.savedFormat === form.apiFormat ? t('已配置，地址不变时留空即可') : 'sk-...'} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
              <span className="mt-1.5 block text-xs text-base-content/45">{form.hasKey ? t('已保存凭证；更换接口地址或格式会清空旧凭证') : t('密钥加密保存，保存后不再回显')}</span>
            </label>
            <div className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("模型")}</span>
              <div className="flex gap-2">
                <input required maxLength={200} value={form.model} disabled={busy || testing} onChange={(event) => update({ model: event.target.value })} className="input h-10 min-w-0 flex-1 rounded-xl border-base-300 shadow-none" placeholder={form.apiFormat === 'anthropic' ? 'claude-sonnet-4-5' : 'gpt-4o-mini'} />
                <button type="button" className="btn h-10 shrink-0 rounded-xl border-base-300 bg-base-100 px-3 font-medium shadow-none hover:bg-base-200" disabled={fetching || busy || testing || !form.baseUrl} onClick={() => void fetchModels()}>
                  <RefreshCw size={14} className={fetching ? 'animate-spin' : ''} />{fetching ? t('获取中…') : t('获取模型')}
                </button>
              </div>
              {options.length > 0 && (
                <div className="mt-2 overflow-hidden rounded-xl border border-base-300 bg-base-100">
                  <div className="flex items-center gap-2 border-b border-base-300/70 bg-base-200/30 px-3 py-2">
                    <Search size={13} className="shrink-0 text-base-content/35" />
                    <input value={optionQuery} onChange={(event) => setOptionQuery(event.target.value)} placeholder={t("搜索端点返回的 {0} 个模型", options.length)} aria-label={t("搜索模型")} className="h-6 min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-base-content/40" />
                    <button type="button" className="shrink-0 text-xs text-base-content/45 hover:text-base-content" onClick={() => { setOptions([]); setOptionQuery('') }}>{t("收起")}</button>
                  </div>
                  <div className="max-h-52 overflow-y-auto p-1">
                    {filteredOptions.map((item) => (
                      <button
                        key={item}
                        type="button"
                        onClick={() => { update({ model: item }); setOptions([]); setOptionQuery('') }}
                        className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left font-mono text-xs transition-colors ${form.model === item ? 'bg-primary/10 font-medium text-primary' : 'text-base-content/70 hover:bg-base-200'}`}
                      >
                        <span className="truncate">{item}</span>
                        {form.model === item && <Check size={14} className="shrink-0" />}
                      </button>
                    ))}
                    {!filteredOptions.length && <div className="px-3 py-4 text-center text-xs text-base-content/45">{t("没有匹配的模型")}</div>}
                  </div>
                </div>
              )}
              {fetchError && <span className="mt-1.5 block text-xs text-error" role="alert">{fetchError}</span>}
            </div>
            {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
            <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
              <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" disabled={busy || testing} onClick={() => void test()}>{testing ? t('测试中…') : t('测试连接')}</button>
              <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" disabled={busy || testing} onClick={onClose}>{t("取消")}</button>
              <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || testing}>{busy ? t('处理中…') : isNew ? t('添加 LLM') : t('保存 LLM')}</button>
            </div>
          </form>
        </section>
      </div>
      {result && <ResultDialog kind={result.kind} title={result.title} message={result.message} onClose={() => setResult(null)} />}
    </>
  )
}

export default function LLMsPage() {
  const session = useChatStore((state) => state.session)
  const token = useChatStore((state) => state.session?.token)
  const login = useChatStore((state) => state.login)
  const profile = useChatStore((state) => state.profile)
  const loadProfile = useChatStore((state) => state.loadProfile)
  const updateProfile = useChatStore((state) => state.updateProfile)
  const [loading, setLoading] = useState(true)
  const [llms, setLlms] = useState<EditableLLM[]>(() => editableFrom(profile?.llms ?? []))
  const [editing, setEditing] = useState<{ item: EditableLLM; isNew: boolean } | null>(null)
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [resultDialog, setResultDialog] = useState<{ kind: 'success' | 'error'; title: string; message: string } | null>(null)

  useEffect(() => {
    if (!token) { setLoading(false); return }
    let active = true
    loadProfile().catch((err) => {
      if (active) setError(err instanceof Error ? err.message : t('无法加载自定义 LLM'))
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [token, loadProfile])

  useEffect(() => {
    if (profile) setLlms(editableFrom(profile.llms))
  }, [profile])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 2600)
    return () => window.clearTimeout(timer)
  }, [notice])

  if (!session) return <Login onLogin={login} />

  function toInputs(items: EditableLLM[]): LLMInput[] {
    return items.map((item) => ({ id: item.id, name: item.name, apiFormat: item.apiFormat, baseUrl: item.baseUrl, model: item.model, apiKey: item.apiKey }))
  }

  async function saveItem(item: EditableLLM) {
    const exists = llms.some((llm) => llm.key === item.key)
    const next = exists ? llms.map((llm) => llm.key === item.key ? item : llm) : [...llms, item]
    const name = profile?.name || session?.login || ''
    const saved = await updateProfile(name, toInputs(next))
    setLlms(editableFrom(saved.llms))
    setNotice(exists ? t('LLM 已保存') : t('LLM 已添加'))
  }

  async function removeLLM(item: EditableLLM) {
    if (busyKey) return
    if (!window.confirm(t("确认删除「{0}」？", item.name || item.model || t('未命名 LLM')))) return
    setBusyKey(item.key)
    setError('')
    try {
      const next = llms.filter((llm) => llm.key !== item.key)
      const name = profile?.name || session?.login || ''
      const saved = await updateProfile(name, toInputs(next))
      setLlms(editableFrom(saved.llms))
      setNotice(t('LLM 已删除'))
    } catch (err) {
      setError(err instanceof Error ? err.message : t('删除失败，请重试'))
    } finally {
      setBusyKey(null)
    }
  }

  async function testSaved(item: EditableLLM) {
    if (!token || busyKey) return
    setBusyKey(item.key)
    setError('')
    try {
      const data = await api.testProfileLLM(token, { id: item.id, apiFormat: item.apiFormat, baseUrl: item.baseUrl, model: item.model, apiKey: '' })
      setResultDialog({ kind: data.ok ? 'success' : 'error', title: data.ok ? t('连接测试成功') : t('连接测试失败'), message: `「${item.name || item.model}」${data.message}` })
    } catch (err) {
      setResultDialog({ kind: 'error', title: t('连接测试失败'), message: `「${item.name || item.model}」${err instanceof Error ? err.message : t('连接测试失败')}` })
    } finally {
      setBusyKey(null)
    }
  }

  return (
    <SettingsShell
      title={t("自定义 LLM")}
      description={t("可添加多个 LLM，供 Bot 分别选择；密钥加密保存在服务端")}
      actions={
        <button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" disabled={llms.length >= 20} onClick={() => setEditing({ item: newEntry(), isNew: true })}>
          <Plus size={15} />{t("添加 LLM")}</button>
      }
    >
      {error && <p className="mb-4 rounded-xl bg-error/10 px-3.5 py-2.5 text-sm text-error" role="alert">{error}</p>}
      <section className="overflow-hidden rounded-2xl border border-base-300/80 bg-base-100 shadow-[0_1px_2px_rgba(16,24,40,0.04)]">
        <div className="flex items-center justify-between px-6 py-5">
          <h2 className="text-base font-semibold tracking-tight">{t("LLM 列表")}</h2>
          <span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{llms.length}/20</span>
        </div>
        {loading && !profile ? (
          <div className="flex items-center justify-center gap-2 border-t border-base-300/70 py-16 text-sm text-base-content/50"><span className="loading loading-spinner loading-sm" />{t("加载中…")}</div>
        ) : !llms.length ? (
          <div className="border-t border-base-300/70 px-6 py-16 text-center text-sm text-base-content/50">{t("还没有自定义 LLM，点击右上角按钮添加")}</div>
        ) : (
          <div className="overflow-x-auto border-t border-base-300/70">
            <table className="w-full text-sm">
              <thead>
                <tr className="whitespace-nowrap border-b border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="py-3 pl-6 pr-4">LLM</th>
                  <th scope="col" className="px-4 py-3">{t("API 地址")}</th>
                  <th scope="col" className="py-3 pl-4 pr-6 text-right">{t("操作")}</th>
                </tr>
              </thead>
              <tbody>
                {llms.map((item) => (
                  <tr key={item.key} className="transition-colors hover:bg-base-200/30">
                    <td className="py-4 pl-6 pr-4">
                      <div className="flex items-center gap-3">
                        <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-base-200 text-base-content/55"><Cpu size={16} strokeWidth={1.8} /></span>
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="font-medium">{item.name || item.model || t('未命名 LLM')}</span>
                            <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${item.hasKey ? 'bg-success/10 text-success' : 'bg-base-200 text-base-content/45'}`}>{item.hasKey ? t('已配置密钥') : t('无密钥')}</span>
                          </div>
                          <div className="mt-0.5 truncate font-mono text-xs text-base-content/45" title={item.model}>{item.model || '—'}</div>
                        </div>
                      </div>
                    </td>
                    <td className="max-w-[320px] px-4 py-4">
                      <div className="truncate font-mono text-xs text-base-content/70" title={item.baseUrl}>{item.baseUrl || '—'}</div>
                      <div className="mt-1 text-xs text-base-content/45">{item.apiFormat === 'anthropic' ? 'Anthropic' : t('OpenAI 兼容')}</div>
                    </td>
                    <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                      <div className="flex items-center justify-end gap-1">
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("测试连接")} aria-label={t("测试连接")} disabled={busyKey !== null} onClick={() => void testSaved(item)}>
                          <PlugZap size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("编辑 LLM")} aria-label={t("编辑 {0}", item.name)} onClick={() => setEditing({ item: { ...item }, isNew: false })}>
                          <Pencil size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" title={t("删除 LLM")} aria-label={t("删除 {0}", item.name)} disabled={busyKey !== null} onClick={() => void removeLLM(item)}>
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
      </section>
      {editing && (
        <LLMDialog
          token={token ?? ''}
          initial={editing.item}
          isNew={editing.isNew}
          onClose={() => setEditing(null)}
          onSave={saveItem}
        />
      )}
      {resultDialog && <ResultDialog kind={resultDialog.kind} title={resultDialog.title} message={resultDialog.message} onClose={() => setResultDialog(null)} />}
      {notice && <div role="status" className="fixed bottom-8 left-1/2 z-50 flex max-w-[90vw] -translate-x-1/2 items-center gap-2.5 rounded-xl border border-base-300 bg-base-100 p-3 text-sm shadow-lg"><CheckCircle2 size={18} className="shrink-0 text-primary" /><span>{notice}</span><button className="btn btn-ghost btn-xs btn-circle" onClick={() => setNotice('')} aria-label={t("关闭提示")}><X size={14} /></button></div>}
    </SettingsShell>
  )
}
