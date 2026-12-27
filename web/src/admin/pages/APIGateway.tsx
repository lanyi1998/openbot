import { useState } from 'react'
import { Copy, Globe, Pencil, Plus, Sparkles, Trash2, X } from 'lucide-react'
import { GenerateSkillDialog } from './Skills'
import { copyText } from '../../lib/format'
import { t } from '../../lib/i18n'
import { adminApi, type GatewayAPI } from '../api'
import { useAdminStore } from '../store'
import { Alert, CardHeader, EmptyState, LoadingState, MessageDialog, PageHeader, Panel, Switch, useAdminLoad } from '../ui'

const blank: GatewayAPI = { name: '', endpoint: '' }

export default function APIGateway() {
  const token = useAdminStore(state => state.session!.token)
  const { data, loading, error, reload } = useAdminLoad(() => adminApi.listAPIs(token), [token])
  const [form, setForm] = useState<GatewayAPI | null>(null)
  const [gateway, setGateway] = useState<GatewayAPI | null>(null)
  const [notice, setNotice] = useState<{ kind: 'success' | 'error'; message: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [formError, setFormError] = useState('')

  function closeForm() {
    setForm(null)
    setFormError('')
  }

  async function copyAddress(address: string) {
    try {
      await copyText(address)
      setNotice({ kind: 'success', message: t('网关地址已复制') })
    } catch {
      setNotice({ kind: 'error', message: t('剪贴板不可用，请手动复制网关地址。') })
    }
  }

  async function toggleEnabled(row: GatewayAPI) {
    if (busyId) return
    setBusyId(row.id ?? null)
    try {
      await adminApi.saveAPI(token, { id: row.id, name: row.name, endpoint: row.endpoint, enabled: !row.enabled })
      await reload()
    } catch (err) {
      setNotice({ kind: 'error', message: err instanceof Error ? err.message : t('操作失败') })
    } finally {
      setBusyId(null)
    }
  }

  async function change(row: GatewayAPI, remove = false) {
    if (busy) return
    if (remove && !window.confirm(t('确认删除「{0}」？', row.name))) return
    setBusy(true)
    setFormError('')
    try {
      if (remove && row.id) await adminApi.deleteAPI(token, row.id)
      else await adminApi.saveAPI(token, row)
      setForm(null)
      await reload()
    } catch (err) {
      const message = err instanceof Error ? err.message : t('操作失败')
      if (remove) setNotice({ kind: 'error', message })
      else setFormError(message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <PageHeader title={t('API 网关')} description={t('在请求头、查询参数、表单或 JSON 中使用 {KEY}，网关会自动替换为真实密钥。')}
        actions={<button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" disabled={busy || !!form} onClick={() => { setFormError(''); setForm(blank) }}>
          <Plus size={15} />{t('添加 API')}
        </button>} />
      <Alert>{error}</Alert>
      {gateway && <GenerateSkillDialog token={token} gateway={gateway}
        onClose={() => setGateway(null)}
        onGenerated={({ name }) => {
          setGateway(null)
          setNotice({ kind: 'success', message: t('已保存到公用 Skill「{0}」', name) })
        }} />}
      {form && <dialog className="m-auto max-h-[90dvh] w-[calc(100%-2rem)] max-w-xl overflow-y-auto rounded-2xl border border-base-300/70 bg-base-100 text-base-content shadow-xl backdrop:bg-black/30 backdrop:backdrop-blur-[2px]" aria-labelledby="api-dialog-title"
        ref={dialog => { if (dialog && !dialog.open) dialog.showModal() }}
        onCancel={event => { event.preventDefault(); if (!busy) closeForm() }}>
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-primary/10 text-primary"><Globe size={18} /></span>
            <div>
              <h2 id="api-dialog-title" className="text-base font-semibold">{form.id ? t('编辑 API') : t('添加 API')}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{t('每个网关地址只转发到指定的 API 地址。')}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" disabled={busy} onClick={closeForm} aria-label={t('关闭')}><X size={18} /></button>
        </div>
        <form className="grid gap-5 px-6 py-6" onSubmit={event => { event.preventDefault(); void change(form) }}>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t('API 名称')}</span>
            <input className="input h-10 w-full rounded-xl border-base-300 shadow-none" autoFocus required maxLength={100} placeholder={t('例如文章搜索')} value={form.name} onChange={e => setForm({ ...form, name: e.target.value })} />
          </label>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{t('API 地址')}</span>
            <input className="input h-10 w-full rounded-xl border-base-300 shadow-none" required placeholder="https://api.example.com/v1/search" value={form.endpoint} onChange={e => setForm({ ...form, endpoint: e.target.value })} />
          </label>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">API Key</span>
            <input className="input h-10 w-full rounded-xl border-base-300 shadow-none" type="password" autoComplete="new-password" required={!form.id} placeholder={form.id ? t('留空保留原密钥') : t('请输入 API Key')} value={form.key ?? ''} onChange={e => setForm({ ...form, key: e.target.value })} />
          </label>
          <Alert>{formError}</Alert>
          <div className="flex justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none" disabled={busy} onClick={closeForm}>{t('取消')}</button>
            <button className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || !form.name.trim() || !form.endpoint.trim() || (!form.id && !form.key)}>{form.id ? t('保存') : t('添加 API')}</button>
          </div>
        </form>
      </dialog>}
      <Panel>
        <CardHeader
          title={t('API 列表')}
          extra={<span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{data?.apis.length ?? 0} {t('个 API')}</span>}
        />
        {loading && !data ? <LoadingState /> : !data?.apis.length ? (
          <EmptyState icon={<Globe size={28} />}>{t('添加 API 后，可在对应地址旁生成 Skill。')}</EmptyState>
        ) : (
          <div className="overflow-x-auto border-t border-base-300/70">
            <table className="w-full min-w-[820px] table-fixed text-sm">
              <thead>
                <tr className="whitespace-nowrap border-y border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="w-[26%] py-3 pl-6 pr-4">{t('API 名称')}</th>
                  <th scope="col" className="px-4 py-3">{t('网关地址')}</th>
                  <th scope="col" className="w-40 px-4 py-3">{t('调用次数')}</th>
                  <th scope="col" className="w-24 px-4 py-3">{t('状态')}</th>
                  <th scope="col" className="w-40 py-3 pl-4 pr-6 text-right">{t('操作')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-base-300/70">
                {data.apis.map(row => {
                  const address = data.baseUrl + '/' + row.id
                  return (
                    <tr key={row.id} className="transition-colors hover:bg-base-200/30">
                      <td className="py-4 pl-6 pr-4">
                        <div className="flex items-center gap-3">
                          <span className={`grid size-9 shrink-0 place-items-center rounded-xl ${row.enabled === false ? 'bg-base-200 text-base-content/40' : 'bg-primary/10 text-primary'}`}><Globe size={16} strokeWidth={1.8} /></span>
                          <div className="min-w-0" title={row.endpoint}>
                            <div className={`truncate font-medium ${row.enabled === false ? 'text-base-content/50' : ''}`}>{row.name}</div>
                            <div className="mt-0.5 truncate font-mono text-xs text-base-content/45">{row.endpoint}</div>
                          </div>
                        </div>
                      </td>
                      <td className="px-4 py-4">
                        <div className="flex items-center gap-2">
                          <code className="min-w-0 select-all truncate text-xs text-base-content/70" title={address}>{address}</code>
                          <button type="button" className="btn btn-circle btn-ghost btn-sm h-8 w-8 shrink-0 text-base-content/45 hover:text-base-content" title={t('复制网关地址')} aria-label={t('复制网关地址')} onClick={() => void copyAddress(address)}>
                            <Copy size={14} />
                          </button>
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-4 text-xs tabular-nums">
                        <div>
                          <span className="text-success">{t('成功')} {row.successCount ?? 0}</span>
                          <span className={`ml-3 ${row.failureCount ? 'text-error' : 'text-base-content/45'}`}>{t('失败')} {row.failureCount ?? 0}</span>
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-4">
                        <Switch active={row.enabled !== false} disabled={busyId !== null || busy} label={row.enabled === false ? t('启用该 API') : t('停用该 API')} onToggle={() => void toggleEnabled(row)} />
                      </td>
                      <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                        <div className="inline-flex items-center gap-1">
                          <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t('生成 Skill')} aria-label={t('生成 Skill')} disabled={busy || busyId !== null} onClick={() => {
                            setFormError('')
                            setGateway(row)
                          }}>
                            <Sparkles size={15} />
                          </button>
                          <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t('编辑 API')} aria-label={t('编辑 API')} disabled={busy || busyId !== null} onClick={() => { setFormError(''); setForm(row) }}>
                            <Pencil size={15} />
                          </button>
                          <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" title={t('删除 API')} aria-label={t('删除 API')} disabled={busy || busyId !== null} onClick={() => void change(row, true)}>
                            <Trash2 size={15} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
      {notice && <MessageDialog kind={notice.kind} message={notice.message} onClose={() => setNotice(null)} />}
    </div>
  )
}
