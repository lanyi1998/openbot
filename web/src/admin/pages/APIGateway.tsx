import { useState } from 'react'
import { Sparkles } from 'lucide-react'
import { GenerateSkillDialog } from './Skills'
import { t } from '../../lib/i18n'
import { adminApi, type GatewayAPI } from '../api'
import { useAdminStore } from '../store'
import { Alert, LoadingState, PageHeader, Panel, useAdminLoad } from '../ui'

const blank: GatewayAPI = { host: '' }

export default function APIGateway() {
  const token = useAdminStore(state => state.session!.token)
  const { data, loading, error, reload } = useAdminLoad(() => adminApi.listAPIs(token), [token])
  const [form, setForm] = useState<GatewayAPI | null>(null)
  const [addingSkill, setAddingSkill] = useState(false)
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')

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
      <PageHeader title={t('API 网关')} description={t('仅允许访问配置的路径及其子路径。Skill 在网关地址后追加子路径，在请求头、查询参数、表单或 JSON 中填入占位 Key。')}
        actions={<div className="flex flex-wrap gap-2">
          <button className="btn" disabled={busy || !!form || loading} onClick={() => {
            setFailure('')
            setSuccess('')
            setAddingSkill(true)
            if (!data?.apis.length) setForm(blank)
          }}><Sparkles size={16} />{t('添加 Skill')}</button>
          <button className="btn btn-primary" disabled={!!form} onClick={() => setForm(blank)}>{t('添加 API')}</button>
        </div>} />
      <Alert>{failure || error}</Alert>
      <Alert kind="success">{success}</Alert>
      {addingSkill && form && <Alert kind="info">{t('保存第一个 API 后，将自动打开添加 Skill 窗口。')}</Alert>}
      {addingSkill && !form && !!data?.apis.length && <GenerateSkillDialog token={token} gateways={data.apis}
        onClose={() => setAddingSkill(false)}
        onGenerated={({ name }) => {
          setAddingSkill(false)
          setSuccess(t('已保存到公用 Skill「{0}」', name))
        }} />}
      {form && <Panel>
        <form className="grid gap-4 p-5 sm:grid-cols-2" onSubmit={event => { event.preventDefault(); void change(form) }}>
          <label>{t('地址前缀')}<input className="input w-full" required placeholder="https://api.example.com/v1/search" value={form.host} onChange={e => setForm({ ...form, host: e.target.value })} /></label>
          <label>API Key<input className="input w-full" type="password" autoComplete="new-password" required={!form.id} placeholder={form.id ? t('留空保留原密钥') : ''} value={form.key ?? ''} onChange={e => setForm({ ...form, key: e.target.value })} /></label>
          <div className="flex justify-end gap-2 sm:col-span-2">
            <button type="button" className="btn" disabled={busy} onClick={() => { setForm(null); setAddingSkill(false) }}>{t('取消')}</button>
            <button className="btn btn-primary" disabled={busy}>{t('保存')}</button>
          </div>
        </form>
      </Panel>}
      {loading && !data && <LoadingState />}
      {data?.apis.map(row => <Panel key={row.id}>
        <div className="space-y-3 p-5">
          <div className="flex flex-wrap items-center gap-3">
            <strong className="mr-auto break-all">{row.host}</strong>
            <button className="btn btn-sm" disabled={!!form} onClick={() => setForm(row)}>{t('编辑')}</button>
            <button className="btn btn-sm btn-ghost text-error" disabled={busy || !!form} onClick={() => void change(row, true)}>{t('删除')}</button>
          </div>
          <p className="text-sm">{t('网关地址')}</p>
          <pre className="overflow-auto rounded-lg bg-base-200 p-3 text-sm">{data.baseUrl}/{row.id}{new URL(row.host).pathname}</pre>
          <p className="text-sm">{t('占位 Key')}</p>
          <code className="block select-all break-all">{row.placeholder}</code>
        </div>
      </Panel>)}
    </div>
  )
}
