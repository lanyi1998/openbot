import { t } from '../../lib/i18n'
import { useEffect, useState } from 'react'
import { Check, Pencil, Plug, PlugZap, Plus, RefreshCw, Search, Trash2, X } from 'lucide-react'
import { adminApi } from '../api'
import { useAdminStore } from '../store'
import type { AdminMCPServer, AdminMCPTool } from '../types'
import { Alert, CardHeader, EmptyState, LoadingState, MessageDialog, PageHeader, Panel, Switch, useAdminLoad } from '../ui'

interface MCPFormState {
  name: string
  endpoint: string
  token: string
  allowedTools: string
  enabled: boolean
}

function emptyMCPForm(): MCPFormState {
  return { name: '', endpoint: '', token: '', allowedTools: '', enabled: true }
}

function formFromServer(server: AdminMCPServer): MCPFormState {
  return { name: server.name, endpoint: server.endpoint, token: '', allowedTools: server.allowedTools, enabled: server.enabled }
}

function splitTools(value: string) {
  return value.split(',').map((item) => item.trim()).filter(Boolean)
}

function toolMessage(tools: AdminMCPTool[]) {
  return tools.length ? t('连接成功，可用工具：') + tools.map((tool) => tool.name).join('、') : t('连接成功，未返回可用工具')
}

function ToolPicker({ token, serverId, endpoint, bearerToken, value, onChange }: {
  token: string
  serverId?: string
  endpoint: string
  bearerToken: string
  value: string
  onChange: (value: string) => void
}) {
  const [tools, setTools] = useState<AdminMCPTool[]>([])
  const [toolQuery, setToolQuery] = useState('')
  const [discovering, setDiscovering] = useState(false)
  const [error, setError] = useState('')
  const selected = splitTools(value)

  useEffect(() => {
    setTools([])
    setToolQuery('')
    setError('')
  }, [endpoint])

  async function discover() {
    if (discovering) return
    if (!endpoint.trim()) {
      setError(t('请先填写 Streamable HTTP 地址'))
      return
    }
    setDiscovering(true)
    setError('')
    try {
      const data = await adminApi.discoverMCPTools(token, serverId, endpoint.trim(), bearerToken)
      setTools(data.tools)
      if (!data.tools.length) setError(t('该端点没有返回可用工具'))
    } catch (err) {
      setTools([])
      setError(err instanceof Error ? err.message : t('获取工具列表失败'))
    } finally {
      setDiscovering(false)
    }
  }

  function toggle(name: string) {
    const next = selected.includes(name) ? selected.filter((item) => item !== name) : [...selected, name]
    onChange(next.join(','))
  }

  const query = toolQuery.trim().toLowerCase()
  const filtered = tools.filter((item) => item.name.toLowerCase().includes(query) || item.description.toLowerCase().includes(query))
  const allSelected = filtered.length > 0 && filtered.every((item) => selected.includes(item.name))

  function toggleAll() {
    const names = filtered.map((item) => item.name)
    const next = allSelected ? selected.filter((name) => !names.includes(name)) : Array.from(new Set([...selected, ...names]))
    onChange(next.join(','))
  }

  return (
    <div className="block">
      <span className="mb-1.5 block text-sm font-medium">{t("允许的工具名")} <span className="font-normal text-base-content/40">{t("英文逗号分隔")}</span></span>
      <div className="flex gap-2">
        <input value={value} onChange={(event) => onChange(event.target.value)} placeholder={t("需要暴露工具时填写；留空则不暴露")} className="input h-10 min-w-0 flex-1 rounded-xl border-base-300 shadow-none" />
        <button type="button" className="btn h-10 shrink-0 rounded-xl border-base-300 bg-base-100 px-3 font-medium shadow-none hover:bg-base-200" disabled={discovering} onClick={() => void discover()}>
          <RefreshCw size={14} className={discovering ? 'animate-spin' : ''} />{discovering ? t('获取中…') : t('获取工具')}
        </button>
      </div>
      {error && <span className="mt-1.5 block text-xs text-error" role="alert">{error}</span>}
      {tools.length > 0 && (
        <div className="mt-2 overflow-hidden rounded-xl border border-base-300 bg-base-100">
          <div className="flex items-center gap-2 border-b border-base-300/70 bg-base-200/30 px-3 py-2">
            <Search size={13} className="shrink-0 text-base-content/35" />
            <input value={toolQuery} onChange={(event) => setToolQuery(event.target.value)} placeholder={t("搜索端点返回的 {0} 个工具", tools.length)} aria-label={t("搜索工具")} className="h-6 min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-base-content/40" />
            {filtered.length > 0 && <button type="button" className="shrink-0 text-xs text-primary hover:underline" onClick={toggleAll}>{allSelected ? t('取消全选') : t('全选')}</button>}
            <button type="button" className="shrink-0 text-xs text-base-content/45 hover:text-base-content" onClick={() => setTools([])}>{t("收起")}</button>
          </div>
          <div className="max-h-52 overflow-y-auto p-1">
            {filtered.length ? filtered.map((item) => {
              const active = selected.includes(item.name)
              return (
                <button
                  key={item.name}
                  type="button"
                  onClick={() => toggle(item.name)}
                  title={item.description || undefined}
                  className={`flex w-full items-start justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors ${active ? 'bg-primary/10 text-primary' : 'text-base-content/70 hover:bg-base-200'}`}
                >
                  <span className="min-w-0">
                    <span className={`block truncate font-mono text-xs ${active ? 'font-medium' : ''}`}>{item.name}</span>
                    {item.description && <span className="mt-0.5 line-clamp-2 block text-xs leading-relaxed text-base-content/45">{item.description}</span>}
                  </span>
                  {active && <Check size={14} className="mt-0.5 shrink-0" />}
                </button>
              )
            }) : <div className="px-3 py-4 text-center text-xs text-base-content/45">{t("没有匹配的工具")}</div>}
          </div>
        </div>
      )}
    </div>
  )
}

function MCPDialog({ token, server, onClose, onChanged }: { token: string; server?: AdminMCPServer; onClose: () => void; onChanged: () => Promise<void> | void }) {
  const editing = !!server
  const [form, setForm] = useState<MCPFormState>(() => server ? formFromServer(server) : emptyMCPForm())
  const [busy, setBusy] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState('')
  const [resultDialog, setResultDialog] = useState<{ kind: 'success' | 'error'; title: string; message: string } | null>(null)

  function update<K extends keyof MCPFormState>(key: K, value: MCPFormState[K]) {
    setForm((current) => ({ ...current, [key]: value }))
  }

  async function test() {
    if (busy || testing) return
    setTesting(true)
    try {
      const data = await adminApi.discoverMCPTools(token, server?.id, form.endpoint.trim(), form.token)
      setResultDialog({ kind: 'success', title: t('连接测试成功'), message: `「${form.name || form.endpoint}」${toolMessage(data.tools)}` })
    } catch (err) {
      setResultDialog({ kind: 'error', title: t('连接测试失败'), message: `「${form.name || form.endpoint}」${err instanceof Error ? err.message : t('MCP 连接失败')}` })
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
      await adminApi.saveMCP(token, { ...form, id: server?.id })
      await onChanged()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : editing ? t('保存 MCP 服务失败') : t('添加 MCP 服务失败'))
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
              <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary"><Plug size={18} /></span>
              <div>
                <h2 className="text-base font-semibold">{editing ? t('编辑 MCP 服务') : t('添加 MCP 服务')}</h2>
                <p className="mt-0.5 text-sm text-base-content/55">{editing ? t('修改 MCP 服务配置，Token 留空则保留原值') : t('注册远程 Streamable HTTP MCP，凭证保存后不再回显')}</p>
              </div>
            </div>
            <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t('关闭')}><X size={18} /></button>
          </div>
          <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
            <div className="grid gap-5 sm:grid-cols-2">
              <label className="block">
                <span className="mb-1.5 block text-sm font-medium">{t("名称")}</span>
                <input required value={form.name} onChange={(event) => update('name', event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={t("例如 Search Service")} />
              </label>
              <label className="block">
                <span className="mb-1.5 block text-sm font-medium">Bearer Token</span>
                <input type="password" autoComplete="new-password" value={form.token} onChange={(event) => update('token', event.target.value)} placeholder={editing ? t("留空则保留原 Token") : t("可选")} className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
              </label>
            </div>
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("Streamable HTTP 地址")}</span>
              <input type="url" required value={form.endpoint} onChange={(event) => update('endpoint', event.target.value)} placeholder="https://example.com/mcp" className="input h-10 w-full rounded-xl border-base-300 shadow-none" />
            </label>
            <ToolPicker token={token} serverId={server?.id} endpoint={form.endpoint} bearerToken={form.token} value={form.allowedTools} onChange={(value) => update('allowedTools', value)} />
            <label className="flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-base-300/70 bg-base-200/20 px-4 py-3.5 text-sm">
              <span>
                <span className="block font-medium">{t("启用该服务")}</span>
                <span className="mt-0.5 block text-xs text-base-content/45">{t("停用后 Bot 无法发现该服务的工具")}</span>
              </span>
              <input type="checkbox" checked={form.enabled} onChange={(event) => update('enabled', event.target.checked)} className="toggle toggle-sm" />
            </label>
            {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
            <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
              <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" disabled={busy || testing} onClick={() => void test()}>{testing ? t('测试中…') : t('测试并发现工具')}</button>
              <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("取消")}</button>
              <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || testing || !form.name.trim() || !form.endpoint.trim()}>{busy ? t('处理中…') : editing ? t('保存') : t('添加服务')}</button>
            </div>
          </form>
        </section>
      </div>
      {resultDialog && <MessageDialog kind={resultDialog.kind} title={resultDialog.title} message={resultDialog.message} onClose={() => setResultDialog(null)} />}
    </>
  )
}

export default function MCPServices() {
  const token = useAdminStore((state) => state.session!.token)
  const { data, loading, error, reload } = useAdminLoad(() => adminApi.mcpList(token), [token])
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<AdminMCPServer | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [notice, setNotice] = useState<{ kind: 'success' | 'error'; title?: string; message: string } | null>(null)

  async function toggleEnabled(server: AdminMCPServer) {
    if (busyId !== null) return
    setBusyId(server.id)
    setNotice(null)
    try {
      await adminApi.saveMCP(token, { id: server.id, name: server.name, endpoint: server.endpoint, token: '', allowedTools: server.allowedTools, enabled: !server.enabled })
      await reload()
    } catch (err) {
      setNotice({ kind: 'error', message: err instanceof Error ? err.message : t('保存 MCP 服务失败') })
    } finally {
      setBusyId(null)
    }
  }

  async function testServer(server: AdminMCPServer) {
    if (busyId !== null) return
    setBusyId(server.id)
    setNotice(null)
    try {
      const data = await adminApi.discoverMCPTools(token, server.id, server.endpoint, '')
      setNotice({ kind: 'success', title: t('连接测试成功'), message: `「${server.name}」${toolMessage(data.tools)}` })
    } catch (err) {
      setNotice({ kind: 'error', title: t('连接测试失败'), message: `「${server.name}」${err instanceof Error ? err.message : t('MCP 连接失败')}` })
    } finally {
      setBusyId(null)
    }
  }

  async function removeServer(server: AdminMCPServer) {
    if (busyId !== null) return
    if (!window.confirm(t("确认删除 MCP 服务「{0}」？", server.name))) return
    setBusyId(server.id)
    setNotice(null)
    try {
      await adminApi.deleteMCP(token, server.id)
      await reload()
    } catch (err) {
      setNotice({ kind: 'error', message: err instanceof Error ? err.message : t('删除 MCP 服务失败') })
    } finally {
      setBusyId(null)
    }
  }

  return (
    <>
      <PageHeader
        title={t("MCP 服务")}
        description={t("所有 Bot 共用的远程 MCP 连接")}
        actions={<button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" onClick={() => setAdding(true)}><Plus size={15} />{t("添加服务")}</button>}
      />
      <Alert>{error}</Alert>
      <Panel>
        <CardHeader
          title={t("已配置的服务")}
          extra={<span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{data?.length ?? 0} {t("个服务")}</span>}
        />
        {loading && !data ? <LoadingState /> : !data?.length ? (
          <EmptyState icon={<Plug size={28} />}>{t("暂未配置 MCP 服务，点击右上角“添加服务”开始配置")}</EmptyState>
        ) : (
          <div className="overflow-x-auto border-t border-base-300/70">
            <table className="w-full text-sm">
              <thead>
                <tr className="whitespace-nowrap border-y border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="py-3 pl-6 pr-4">{t("名称")}</th>
                  <th scope="col" className="px-4 py-3">{t("Streamable HTTP 地址")}</th>
                  <th scope="col" className="px-4 py-3">{t("允许的工具名")}</th>
                  <th scope="col" className="px-4 py-3">{t("状态")}</th>
                  <th scope="col" className="py-3 pl-4 pr-6 text-right">{t("操作")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-base-300/70">
                {data.map((server) => (
                  <tr key={server.id} className="transition-colors hover:bg-base-200/30">
                    <td className="whitespace-nowrap py-4 pl-6 pr-4">
                      <div className="flex items-center gap-3">
                        <span className={`grid size-9 shrink-0 place-items-center rounded-xl ${server.enabled ? 'bg-primary/10 text-primary' : 'bg-base-200 text-base-content/55'}`}><Plug size={16} strokeWidth={1.8} /></span>
                        <span className={`font-medium ${server.enabled ? '' : 'text-base-content/50'}`}>{server.name}</span>
                      </div>
                    </td>
                    <td className="max-w-[320px] px-4 py-4">
                      <div className="truncate font-mono text-xs text-base-content/70" title={server.endpoint}>{server.endpoint}</div>
                      <div className="mt-1 text-xs text-base-content/45">{server.hasToken ? t('已配置 Token') : t('无 Token')}</div>
                    </td>
                    <td className="px-4 py-4 text-base-content/60">
                      <div className="line-clamp-2 max-w-[220px] whitespace-normal break-words font-mono text-xs" title={server.allowedTools}>{(splitTools(server.allowedTools).join(', ')) || '—'}</div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-4">
                      <div className="flex items-center gap-2">
                        <Switch active={server.enabled} disabled={busyId !== null} label={server.enabled ? t('停用该服务') : t('启用该服务')} onToggle={() => void toggleEnabled(server)} />
                        <span className={`rounded-full px-2.5 py-0.5 text-xs font-medium ${server.enabled ? 'bg-success/10 text-success' : 'bg-base-200 text-base-content/50'}`}>{server.enabled ? t('已启用') : t('已停用')}</span>
                      </div>
                    </td>
                    <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                      <div className="inline-flex items-center gap-1">
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("测试并发现工具")} aria-label={t("测试并发现工具")} disabled={busyId !== null} onClick={() => void testServer(server)}>
                          <PlugZap size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("编辑 MCP 服务")} aria-label={t("编辑 MCP 服务")} disabled={busyId !== null} onClick={() => setEditing(server)}>
                          <Pencil size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" title={t("删除服务")} aria-label={t("删除服务")} disabled={busyId !== null} onClick={() => void removeServer(server)}>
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
      {adding && <MCPDialog token={token} onClose={() => setAdding(false)} onChanged={reload} />}
      {editing && <MCPDialog token={token} server={editing} onClose={() => setEditing(null)} onChanged={reload} />}
      {notice && <MessageDialog kind={notice.kind} title={notice.title} message={notice.message} onClose={() => setNotice(null)} />}
    </>
  )
}
