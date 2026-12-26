import { useState } from 'react'
import { Globe, Plus, Sparkles, X } from 'lucide-react'
import { GenerateSkillDialog } from './Skills'
import { t } from '../../lib/i18n'
import { adminApi, type GatewayAPI } from '../api'
import { useAdminStore } from '../store'
import { Alert, EmptyState, LoadingState, PageHeader, Panel, useAdminLoad } from '../ui'

const blank: GatewayAPI = { host: '' }

export default function APIGateway() {
  const token = useAdminStore(state => state.session!.token)
  const { data, loading, error, reload } = useAdminLoad(() => adminApi.listAPIs(token), [token])
  const [form, setForm] = useState<GatewayAPI | null>(null)
  const [gateway, setGateway] = useState<GatewayAPI | null>(null)
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')

  function closeForm() {
    setForm(null)
    setFailure('')
  }

  async function change(row: GatewayAPI, remove = false) {
    if (busy) return
    if (remove && !window.confirm(t('确认删除「{0}」？', row.host))) return
    setSuccess('')
    setBusy(true)
    setFailure('')
    try {
      if (remove && row.id) await adminApi.deleteAPI(token, row.id)
      else await adminApi.saveAPI(token, row)
      setForm(null)
      await reload()
    } catch (err) {
      setFailure(err instanceof Error ? err.message : t('操作失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <PageHeader title={t('API 网关')} description={t('在请求头、查询参数、表单或 JSON 中使用 {KEY}，网关会自动替换为真实密钥。')}
        actions={<button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" disabled={busy || !!form} onClick={() => { setFailure(''); setForm(blank) }}>
          <Plus size={15} />{t('添加 API')}
        </button>} />
      <Alert>{form ? error : failure || error}</Alert>
      <Alert kind="success">{success}</Alert>
      {gateway && <GenerateSkillDialog token={token} gateway={gateway}
        onClose={() => setGateway(null)}
        onGenerated={({ name }) => {
          setGateway(null)
          setSuccess(t('已保存到公用 Skill「{0}」', name))
        }} />}
      {form && <dialog className="m-auto max-h-[90dvh] w-[calc(100%-2rem)] max-w-xl overflow-y-auto rounded-2xl border border-base-300/70 bg-base-100 text-base-content shadow-xl backdrop:bg-black/30 backdrop:backdrop-blur-[2px]" aria-labelledby="api-dialog-title"
        ref={dialog => { if (dialog && !dialog.open) dialog.showModal() }}
        onCancel={event => { event.preventDefault(); if (!busy) closeForm() }}>
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-primary/10 text-primary"><Globe size={18} /></span>
            <div>
              <h2 id="api-dialog-title" className="text-base font-semibold">{form.id ? t('编辑 API') : t('添加 API')}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{t('仅允许访问配置的路径及其子路径。')}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" disabled={busy} onClick={closeForm} aria-label={t('关闭')}><X size={18} /></button>
        </div>
        <form className="grid gap-5 px-6 py-6" onSubmit={event => { event.preventDefault(); void change(form) }}>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t('地址前缀')}</span>
            <input className="input h-10 w-full rounded-xl border-base-300 shadow-none" autoFocus required placeholder="https://api.example.com/v1/search" value={form.host} onChange={e => setForm({ ...form, host: e.target.value })} />
          </label>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">API Key</span>
            <input className="input h-10 w-full rounded-xl border-base-300 shadow-none" type="password" autoComplete="new-password" required={!form.id} placeholder={form.id ? t('留空保留原密钥') : t('请输入 API Key')} value={form.key ?? ''} onChange={e => setForm({ ...form, key: e.target.value })} />
          </label>
          <Alert>{failure}</Alert>
          <div className="flex justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none" disabled={busy} onClick={closeForm}>{t('取消')}</button>
            <button className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || !form.host.trim() || (!form.id && !form.key)}>{form.id ? t('保存') : t('添加 API')}</button>
          </div>
        </form>
      </dialog>}
      {loading && !data && <LoadingState />}
      {data?.apis.length === 0 && <Panel><EmptyState icon={<Globe size={28} />}>{t('添加 API 后，可在对应地址旁生成 Skill。')}</EmptyState></Panel>}
      {data?.apis.map(row => <Panel key={row.id}>
        <div className="flex flex-wrap items-center justify-between gap-4 px-6 py-4">
          <div className="flex min-w-0 items-center gap-3.5">
            <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-base-200 text-base-content/55"><Globe size={18} /></span>
            <div className="min-w-0">
              <h2 className="break-all font-medium">{new URL(row.host).host}</h2>
              <p className="mt-1 break-all font-mono text-xs text-base-content/55">{row.host}</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button className="btn btn-sm rounded-xl border-base-300 bg-base-100 shadow-none" disabled={busy} onClick={() => {
              setFailure('')
              setSuccess('')
              setGateway(row)
            }}><Sparkles size={15} />{t('生成 Skill')}</button>
            <button className="btn btn-sm btn-ghost rounded-xl" disabled={busy} onClick={() => { setFailure(''); setForm(row) }}>{t('编辑')}</button>
            <button className="btn btn-sm btn-ghost rounded-xl text-error" disabled={busy} onClick={() => void change(row, true)}>{t('删除')}</button>
          </div>
        </div>
        <dl className="flex flex-wrap gap-5 border-t border-base-300/70 bg-base-200/20 px-6 py-4">
          <div className="min-w-0 flex-1 basis-64">
            <dt className="mb-1.5 text-xs text-base-content/55">{t('网关地址')}</dt>
            <dd className="select-all break-all font-mono text-sm">{data.baseUrl}/{row.id}{new URL(row.host).pathname}</dd>
          </div>
          <div>
            <dt className="mb-1.5 text-xs text-base-content/55">{t('占位 Key')}</dt>
            <dd><code className="select-all rounded-md bg-base-200 px-2 py-1 text-sm">{'{KEY}'}</code></dd>
          </div>
        </dl>
      </Panel>)}
    </div>
  )
}
