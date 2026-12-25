import { t } from '../../lib/i18n'
import { useEffect, useState } from 'react'
import { AlertTriangle, Check, CheckCircle2, Cpu, Pencil, PlugZap, Plus, RefreshCw, Search, Trash2, X } from 'lucide-react'
import { adminApi } from '../api'
import { useAdminStore } from '../store'
import type { AdminLLMInput, AdminLLMModel } from '../types'
import { Alert, CardHeader, EmptyState, LoadingState, PageHeader, Panel, formatCount, useAdminLoad } from '../ui'

function emptyModelForm(): AdminLLMInput {
  return { name: '', apiFormat: 'openai', baseUrl: '', model: '', apiKey: '', contextChars: 131072, enableTools: true, enableVision: true, enabled: true, isDefault: false }
}

function formFromModel(model: AdminLLMModel): AdminLLMInput {
  return {
    name: model.name, apiFormat: model.apiFormat, baseUrl: model.baseUrl, model: model.model, apiKey: '',
    contextChars: model.contextChars, enableTools: true, enableVision: model.enableVision, enabled: model.enabled, isDefault: model.isDefault,
  }
}

function Toggle({ checked, onChange, title, description }: { checked: boolean; onChange: (value: boolean) => void; title: string; description: string }) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-base-300/70 bg-base-200/20 px-4 py-3.5 text-sm">
      <span>
        <span className="block font-medium">{title}</span>
        <span className="mt-0.5 block text-xs text-base-content/45">{description}</span>
      </span>
      <input type="checkbox" checked={checked} onChange={(event) => onChange(event.target.checked)} className="toggle toggle-sm" />
    </label>
  )
}

function ModelFields({ form, hasKey, token, modelId, onChange }: { form: AdminLLMInput; hasKey?: boolean; token: string; modelId: number | null; onChange: (next: AdminLLMInput) => void }) {
  const [options, setOptions] = useState<string[]>([])
  const [optionQuery, setOptionQuery] = useState('')
  const [fetching, setFetching] = useState(false)
  const [fetchError, setFetchError] = useState('')

  useEffect(() => {
    setOptions([])
    setOptionQuery('')
    setFetchError('')
  }, [form.baseUrl, form.apiFormat])

  function update<K extends keyof AdminLLMInput>(key: K, value: AdminLLMInput[K]) {
    onChange({ ...form, [key]: value })
  }

  async function fetchModels() {
    if (fetching) return
    setFetching(true)
    setFetchError('')
    try {
      const data = await adminApi.fetchLLMModels(token, modelId, form)
      setOptions(data.models)
      if (!data.models.length) setFetchError(t('该端点没有返回可用模型'))
      else if (!form.model && data.models.length === 1) update('model', data.models[0])
    } catch (err) {
      setOptions([])
      setFetchError(err instanceof Error ? err.message : t('获取模型列表失败'))
    } finally {
      setFetching(false)
    }
  }

  return (
    <>
      <div className="grid gap-5 sm:grid-cols-2">
        <label className="block">
          <span className="mb-1.5 block text-sm font-medium">{t("名称")}</span>
          <input required value={form.name} onChange={(event) => update('name', event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={t("例如 DeepSeek V4")} />
        </label>
        <label className="block">
          <span className="mb-1.5 block text-sm font-medium">{t("API 格式")}</span>
          <select value={form.apiFormat} onChange={(event) => update('apiFormat', event.target.value)} className="select h-10 w-full rounded-xl border-base-300 shadow-none">
            <option value="openai">{t("OpenAI 兼容（Chat Completions）")}</option>
            <option value="anthropic">Anthropic（Messages API）</option>
          </select>
        </label>
      </div>
      <label className="block">
        <span className="mb-1.5 block text-sm font-medium">{t("API 地址")}</span>
        <input type="url" required value={form.baseUrl} onChange={(event) => update('baseUrl', event.target.value)} placeholder={t("https://api.example.com/v1 或 https://api.anthropic.com")} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
      </label>
      <label className="block">
        <span className="mb-1.5 block text-sm font-medium">API Key</span>
        <input type="password" autoComplete="new-password" value={form.apiKey} onChange={(event) => update('apiKey', event.target.value)} placeholder={hasKey ? t('已配置，地址不变时留空即可') : t('请输入 API Key')} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
        <span className="mt-1.5 block text-xs text-base-content/45">{hasKey ? t('已保存凭证；更换接口地址或格式会清空旧凭证') : t('密钥加密保存，保存后不再回显')}</span>
      </label>
      <div className="block">
        <span className="mb-1.5 block text-sm font-medium">{t("模型")}</span>
        <div className="flex gap-2">
          <input required value={form.model} onChange={(event) => update('model', event.target.value)} className="input h-10 min-w-0 flex-1 rounded-xl border-base-300 shadow-none" placeholder={t("例如 deepseek-v4.1-flash")} />
          <button type="button" className="btn h-10 shrink-0 rounded-xl border-base-300 bg-base-100 px-3 font-medium shadow-none hover:bg-base-200" disabled={fetching || !form.baseUrl} onClick={() => void fetchModels()}>
            <RefreshCw size={14} className={fetching ? 'animate-spin' : ''} />{fetching ? t('获取中…') : t('获取模型')}
          </button>
        </div>
        {options.length > 0 && (
          <div className="mt-2 overflow-hidden rounded-xl border border-base-300 bg-base-100">
            <div className="flex items-center gap-2 border-b border-base-300/70 bg-base-200/30 px-3 py-2">
              <Search size={13} className="shrink-0 text-base-content/35" />
              <input
                value={optionQuery}
                onChange={(event) => setOptionQuery(event.target.value)}
                placeholder={t("搜索端点返回的 {0} 个模型", options.length)}
                aria-label={t("搜索模型")}
                className="h-6 min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-base-content/40"
              />
              <button type="button" className="shrink-0 text-xs text-base-content/45 hover:text-base-content" onClick={() => { setOptions([]); setOptionQuery('') }}>{t("收起")}</button>
            </div>
            <div className="max-h-52 overflow-y-auto p-1">
              {options.filter((item) => item.toLowerCase().includes(optionQuery.trim().toLowerCase())).map((item) => (
                <button
                  key={item}
                  type="button"
                  onClick={() => { update('model', item); setOptions([]); setOptionQuery('') }}
                  className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left font-mono text-xs transition-colors ${form.model === item ? 'bg-primary/10 font-medium text-primary' : 'text-base-content/70 hover:bg-base-200'}`}
                >
                  <span className="truncate">{item}</span>
                  {form.model === item && <Check size={14} className="shrink-0" />}
                </button>
              ))}
              {!options.some((item) => item.toLowerCase().includes(optionQuery.trim().toLowerCase())) && (
                <div className="px-3 py-4 text-center text-xs text-base-content/45">{t("没有匹配的模型")}</div>
              )}
            </div>
          </div>
        )}
        {fetchError && <span className="mt-1.5 block text-xs text-error" role="alert">{fetchError}</span>}
      </div>
      <div className="grid gap-5 sm:grid-cols-2">
        <label className="block">
          <span className="mb-1.5 block text-sm font-medium">{t("上下文窗口")}</span>
          <span className="relative block">
            <input
              type="number"
              step="any"
              required
              value={form.contextChars === 0 ? '' : Math.round((form.contextChars / 1024) * 100) / 100}
              onChange={(event) => update('contextChars', Math.round(Number(event.target.value) * 1024))}
              className="input h-10 w-full rounded-xl border-base-300 pr-10 shadow-none"
              placeholder="128"
            />
            <span className="pointer-events-none absolute right-3.5 top-1/2 -translate-y-1/2 text-xs font-medium text-base-content/40">K</span>
          </span>
        </label>
      </div>
      <Toggle title={t("启用图片输入")} description={t("支持视觉的模型可读取用户发送的图片")} checked={form.enableVision} onChange={(value) => update('enableVision', value)} />
    </>
  )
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

function ModelDialog({ token, model, onClose, onChanged }: { token: string; model?: AdminLLMModel; onClose: () => void; onChanged: () => Promise<void> | void }) {
  const editing = !!model
  const [form, setForm] = useState<AdminLLMInput>(() => model ? formFromModel(model) : emptyModelForm())
  const [busy, setBusy] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState('')
  const [resultDialog, setResultDialog] = useState<{ kind: 'success' | 'error'; title: string; message: string } | null>(null)

  async function test() {
    if (busy || testing) return
    setTesting(true)
    try {
      const data = await adminApi.testLLM(token, model?.id ?? null, form)
      setResultDialog({ kind: 'success', title: t('连接测试成功'), message: `「${form.name || form.model}」${data.message || t('连接测试成功。')}` })
    } catch (err) {
      setResultDialog({ kind: 'error', title: t('连接测试失败'), message: `「${form.name || form.model}」${err instanceof Error ? err.message : t('连接测试失败')}` })
    } finally {
      setTesting(false)
    }
  }

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await adminApi.saveLLM(token, model?.id ?? null, form)
      await onChanged()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : editing ? t('保存模型失败') : t('添加模型失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
    <div className="fixed inset-0 z-50 grid place-items-center overflow-y-auto bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="my-auto w-full max-w-2xl rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Cpu size={18} /></span>
            <div>
              <h2 className="text-base font-semibold">{editing ? t('编辑模型') : t('添加模型')}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{editing ? t('修改模型端点配置，密钥留空则保留原值') : t('注册一个新的模型端点，密钥保存后不再回显')}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
          <ModelFields form={form} hasKey={model?.hasKey} token={token} modelId={model?.id ?? null} onChange={setForm} />
          {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
          <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" disabled={busy || testing} onClick={() => void test()}>{testing ? t('测试中…') : t('测试连接')}</button>
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || testing}>{busy ? t('处理中…') : editing ? t('保存模型') : t('添加模型')}</button>
          </div>
        </form>
      </section>
    </div>
    {resultDialog && <ResultDialog kind={resultDialog.kind} title={resultDialog.title} message={resultDialog.message} onClose={() => setResultDialog(null)} />}
    </>
  )
}

function DefaultSwitch({ active, disabled, onSelect }: { active: boolean; disabled?: boolean; onSelect: () => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={active}
      aria-label={active ? t('当前默认模型') : t('设为默认模型')}
      title={active ? t('当前默认模型') : t('设为默认模型')}
      disabled={disabled || active}
      onClick={onSelect}
      className={`relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors disabled:cursor-default ${active ? 'bg-primary' : 'bg-base-300'}`}
    >
      <span className={`size-4 rounded-full bg-white shadow-sm transition-transform ${active ? 'translate-x-[18px]' : 'translate-x-0.5'}`} />
    </button>
  )
}

export default function LLMSettings() {
  const token = useAdminStore((state) => state.session!.token)
  const { data, loading, error, reload } = useAdminLoad(() => adminApi.llmModels(token), [token])
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<AdminLLMModel | null>(null)
  const [busyId, setBusyId] = useState<number | null>(null)
  const [actionError, setActionError] = useState('')
  const [testDialog, setTestDialog] = useState<{ kind: 'success' | 'error'; title: string; message: string } | null>(null)

  async function setDefault(model: AdminLLMModel) {
    if (busyId !== null) return
    setBusyId(model.id)
    setActionError('')
    try {
      await adminApi.saveLLM(token, model.id, { ...formFromModel(model), enabled: true, isDefault: true })
      await reload()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t('设置默认模型失败'))
    } finally {
      setBusyId(null)
    }
  }

  async function testModel(model: AdminLLMModel) {
    if (busyId !== null) return
    setBusyId(model.id)
    setActionError('')
    try {
      const data = await adminApi.testLLM(token, model.id, formFromModel(model))
      setTestDialog({ kind: 'success', title: t('连接测试成功'), message: `「${model.name}」${data.message || t('连接测试成功。')}` })
    } catch (err) {
      setTestDialog({ kind: 'error', title: t('连接测试失败'), message: `「${model.name}」${err instanceof Error ? err.message : t('连接测试失败')}` })
    } finally {
      setBusyId(null)
    }
  }

  async function removeModel(model: AdminLLMModel) {
    if (busyId !== null) return
    if (!window.confirm(t("确认删除模型「{0}」？", model.name))) return
    setBusyId(model.id)
    setActionError('')
    try {
      await adminApi.deleteLLM(token, model.id)
      await reload()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t('删除模型失败'))
    } finally {
      setBusyId(null)
    }
  }

  return (
    <>
      <PageHeader
        title={t("LLM 网关")}
        description={t("管理多个模型端点，Chat 默认使用已启用的默认模型")}
        actions={<button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" onClick={() => setAdding(true)}><Plus size={15} />{t("添加模型")}</button>}
      />
      <Alert>{error}</Alert>
      <Alert>{actionError}</Alert>
      <Panel>
        <CardHeader
          title={t("模型列表")}
          extra={<span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{data?.length ?? 0} {t("个模型")}</span>}
        />
        {loading && !data ? <LoadingState /> : !data?.length ? (
          <EmptyState icon={<Cpu size={28} />}>{t("尚未配置任何模型，点击右上角“添加模型”开始配置")}</EmptyState>
        ) : (
          <div className="overflow-x-auto border-t border-base-300/70">
            <table className="w-full text-sm">
              <thead>
                <tr className="whitespace-nowrap border-y border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="py-3 pl-6 pr-4">{t("模型")}</th>
                  <th scope="col" className="px-4 py-3">{t("API 地址")}</th>
                  <th scope="col" className="px-4 py-3 text-right">{t("上下文窗口")}</th>
                  <th scope="col" className="px-4 py-3">{t("图片输入")}</th>
                  <th scope="col" className="px-4 py-3">{t("设为默认")}</th>
                  <th scope="col" className="py-3 pl-4 pr-6 text-right">{t("操作")}</th>
                </tr>
              </thead>
              <tbody>
                {data.map((model) => (
                  <tr key={model.id} className="transition-colors hover:bg-base-200/30">
                    <td className="py-4 pl-6 pr-4">
                      <div className="flex items-center gap-3">
                        <span className={`grid size-9 shrink-0 place-items-center rounded-xl ${model.isDefault ? 'bg-primary/10 text-primary' : 'bg-base-200 text-base-content/55'}`}><Cpu size={16} strokeWidth={1.8} /></span>
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="font-medium">{model.name}</span>
                            {model.isDefault && <span className="rounded-full bg-primary/10 px-2 py-0.5 text-[11px] font-medium text-primary">{t("默认")}</span>}
                          </div>
                          <div className="mt-0.5 truncate font-mono text-xs text-base-content/45" title={model.model}>{model.model}</div>
                        </div>
                      </div>
                    </td>
                    <td className="max-w-[280px] px-4 py-4">
                      <div className="truncate font-mono text-xs text-base-content/70" title={model.baseUrl}>{model.baseUrl}</div>
                      <div className="mt-1 text-xs text-base-content/45">{model.apiFormat === 'anthropic' ? 'Anthropic' : t('OpenAI 兼容')} · {model.hasKey ? t('已配置密钥') : t('无密钥')}</div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-4 text-right tabular-nums" title={t("{0} 字符", formatCount(model.contextChars))}>
                      {model.contextChars >= 1024 && model.contextChars % 1024 === 0 ? `${model.contextChars / 1024}K` : formatCount(model.contextChars)}
                    </td>
                    <td className="whitespace-nowrap px-4 py-4">
                      <span className={`inline-flex rounded-full px-2.5 py-1 text-xs font-medium ${model.enableVision ? 'bg-success/10 text-success' : 'bg-base-200 text-base-content/50'}`}>{model.enableVision ? t('已启用') : t('未启用')}</span>
                    </td>
                    <td className="whitespace-nowrap px-4 py-4">
                      <DefaultSwitch active={model.isDefault} disabled={busyId !== null} onSelect={() => void setDefault(model)} />
                    </td>
                    <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                      <div className="inline-flex items-center gap-1">
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("测试连接")} aria-label={t("测试连接")} disabled={busyId !== null} onClick={() => void testModel(model)}>
                          <PlugZap size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("编辑模型")} aria-label={t("编辑模型")} onClick={() => setEditing(model)}>
                          <Pencil size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" title={t("删除模型")} aria-label={t("删除模型")} disabled={busyId !== null} onClick={() => void removeModel(model)}>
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
      {adding && <ModelDialog token={token} onClose={() => setAdding(false)} onChanged={reload} />}
      {editing && <ModelDialog token={token} model={editing} onClose={() => setEditing(null)} onChanged={reload} />}
      {testDialog && <ResultDialog kind={testDialog.kind} title={testDialog.title} message={testDialog.message} onClose={() => setTestDialog(null)} />}
    </>
  )
}
