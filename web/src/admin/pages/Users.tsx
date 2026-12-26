import { t } from '../../lib/i18n'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Eye, Pencil, Trash2, UserPlus, Users as UsersIcon, X } from 'lucide-react'
import { adminApi } from '../api'
import { useAdminStore } from '../store'
import type { AdminUserRow } from '../types'
import { Alert, CardHeader, EmptyState, LoadingState, MessageDialog, PageHeader, Pagination, Panel, StatusPill, useAdminLoad } from '../ui'

function formatTokens(value: number) {
  if (!value) return '0'
  if (value >= 1e9) return `${(value / 1e9).toFixed(2)}B`
  if (value >= 1e6) return `${(value / 1e6).toFixed(2)}M`
  if (value >= 1e3) return `${(value / 1e3).toFixed(1)}K`
  return String(value)
}

function UserDialog({ token, user, onClose, onSaved }: { token: string; user?: AdminUserRow; onClose: () => void; onSaved: (message: string) => void }) {
  const editing = !!user
  const [username, setUsername] = useState(user?.username ?? '')
  const [nickname, setNickname] = useState(user?.nickname ?? '')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (editing && user) {
        await adminApi.updateUser(token, user.id, { username: username.trim(), nickname: nickname.trim(), password })
        onSaved(t('用户已更新。'))
      } else {
        await adminApi.createUser(token, { username: username.trim(), nickname: nickname.trim(), password })
        onSaved(t('用户已创建。'))
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : editing ? t('更新用户失败') : t('创建用户失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-black/30 p-4 backdrop-blur-[2px]">
      <section className="w-full max-w-lg rounded-2xl border border-base-300/70 bg-base-100 shadow-xl">
        <div className="flex items-start justify-between gap-3 border-b border-base-300/70 px-6 py-5">
          <div className="flex items-center gap-3">
            <span className="grid size-10 place-items-center rounded-xl bg-primary/10 text-primary">{editing ? <Pencil size={18} /> : <UserPlus size={18} />}</span>
            <div>
              <h2 className="text-base font-semibold">{editing ? t('编辑用户') : t('新建用户')}</h2>
              <p className="mt-0.5 text-sm text-base-content/55">{editing ? t('修改账号信息与登录密码') : t('创建用于聊天端登录的账号和密码')}</p>
            </div>
          </div>
          <button type="button" className="btn btn-circle btn-ghost btn-sm text-base-content/50" onClick={onClose} aria-label={t("关闭")}><X size={18} /></button>
        </div>
        <form onSubmit={(event) => void submit(event)} className="grid gap-5 px-6 py-6">
          <div className="grid gap-5 sm:grid-cols-2">
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("用户名")}</span>
              <input name="username" required maxLength={50} autoComplete="off" value={username} onChange={(event) => setUsername(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={t("字母、数字、_ . -")} />
            </label>
            <label className="block">
              <span className="mb-1.5 block text-sm font-medium">{t("昵称")} <span className="font-normal text-base-content/40">{t("可选")}</span></span>
              <input name="nickname" maxLength={50} value={nickname} onChange={(event) => setNickname(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={t("显示名称")} />
            </label>
          </div>
          <label className="block">
            <span className="mb-1.5 block text-sm font-medium">{editing ? t('新密码') : t('密码')}</span>
            <input type="password" name="password" required={!editing} minLength={8} maxLength={72} autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} className="input h-10 w-full rounded-xl border-base-300 shadow-none" placeholder={editing ? t('留空则不修改密码') : t('8–72 字节')} />
            <span className="mt-1.5 block text-xs text-base-content/45">{editing ? t('留空保持原密码不变') : t('用户使用该用户名和密码登录聊天端')}</span>
          </label>
          {error && <p className="rounded-xl bg-error/10 px-3 py-2 text-sm text-error" role="alert">{error}</p>}
          <div className="flex items-center justify-end gap-2 border-t border-base-300/70 pt-5">
            <button type="button" className="btn h-10 rounded-xl border-base-300 bg-base-100 px-4 shadow-none hover:bg-base-200" onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="btn btn-primary h-10 rounded-xl px-5" disabled={busy || !username.trim() || (!editing && !password)}>{busy ? t('处理中…') : editing ? t('保存修改') : t('创建用户')}</button>
          </div>
        </form>
      </section>
    </div>
  )
}

export default function Users() {
  const token = useAdminStore((state) => state.session!.token)
  const [params, setParams] = useSearchParams()
  const page = Math.max(1, Number(params.get('page')) || 1)
  const { data, loading, error, reload } = useAdminLoad(() => adminApi.users(token, page), [token, page])
  const [notice, setNotice] = useState<{ kind: 'success' | 'error'; message: string } | null>(null)
  const [dialog, setDialog] = useState<{ user?: AdminUserRow } | null>(null)
  const [busyId, setBusyId] = useState<number | null>(null)

  function goPage(next: number) {
    setParams(next > 1 ? { page: String(next) } : {})
  }

  async function removeUser(userId: number) {
    if (busyId !== null) return
    if (!window.confirm(t('确认删除该用户及其全部 Bot、群聊、消息、文件和工作区数据？'))) return
    setBusyId(userId)
    setNotice(null)
    try {
      await adminApi.deleteUser(token, userId)
      setNotice({ kind: 'success', message: t('用户及相关数据已删除。') })
      await reload()
    } catch (err) {
      setNotice({ kind: 'error', message: err instanceof Error ? err.message : t('删除用户失败') })
    } finally {
      setBusyId(null)
    }
  }

  return (
    <>
      <PageHeader
        title={t("用户")}
        description={t("管理用户账号、状态与 Bot 用量")}
        actions={<button type="button" className="btn btn-primary h-9 rounded-xl px-4 font-medium" onClick={() => setDialog({})}><UserPlus size={15} />{t("新建用户")}</button>}
      />
      <Alert>{error}</Alert>
      <Panel>
        <CardHeader
          title={t("用户列表")}
          extra={data && <span className="rounded-full border border-base-300/70 bg-base-200/30 px-3 py-1 text-xs font-medium text-base-content/55">{t("共")} {data.total} {t("位用户")}</span>}
        />
        {loading && !data ? <LoadingState /> : !data?.users.length ? <EmptyState icon={<UsersIcon size={28} />}>{t("暂无用户记录")}</EmptyState> : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="whitespace-nowrap border-y border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                  <th scope="col" className="py-3 pl-6 pr-4">{t("用户名")}</th>
                  <th scope="col" className="px-4 py-3">{t("邮箱")}</th>
                  <th scope="col" className="px-4 py-3">{t("状态")}</th>
                  <th scope="col" className="px-4 py-3 text-right">Bots</th>
                  <th scope="col" className="px-4 py-3 text-right">{t("Token 用量")}</th>
                  <th scope="col" className="py-3 pl-4 pr-5 text-right">{t("操作")}</th>
                </tr>
              </thead>
              <tbody>
                {data.users.map((user) => (
                  <tr key={user.id} className="transition-colors hover:bg-base-200/30">
                    <td className="whitespace-nowrap py-4 pl-6 pr-4">
                      <div className="flex items-center gap-2">
                        <span className="text-[15px] font-medium leading-tight">{user.username || '—'}</span>
                        <span className="font-mono text-xs text-base-content/35">#{user.id}</span>
                      </div>
                    </td>
                    <td className="max-w-[260px] truncate px-4 py-4 text-base-content/65" title={user.email}>{user.email}</td>
                    <td className="whitespace-nowrap px-4 py-4">
                      <StatusPill active={!user.isDelete} />
                    </td>
                    <td className="whitespace-nowrap px-4 py-4 text-right tabular-nums">
                      <div className="font-medium">{user.botCount}</div>
                      {user.queued + user.running > 0 && <div className="mt-1 text-xs text-base-content/45">{user.queued} {t("排队 ·")} {user.running} {t("运行")}</div>}
                    </td>
                    <td className="whitespace-nowrap px-4 py-4 text-right tabular-nums">
                      <div className="flex items-baseline justify-end gap-2">
                        <span className="text-[11px] text-base-content/40">{t("入")}</span>
                        <span className="text-base-content/70">{formatTokens(user.inputTokens)}</span>
                      </div>
                      <div className="mt-1 flex items-baseline justify-end gap-2">
                        <span className="text-[11px] text-base-content/40">{t("出")}</span>
                        <span className="text-base-content/70">{formatTokens(user.outputTokens)}</span>
                      </div>
                    </td>
                    <td className="whitespace-nowrap py-4 pl-4 pr-6 text-right">
                      <div className="flex items-center justify-end gap-1">
                        <Link to={`/users/${user.id}`} className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("查看详情")} aria-label={t("查看详情")}>
                          <Eye size={15} />
                        </Link>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/45 hover:bg-base-200 hover:text-base-content" title={t("编辑用户")} aria-label={t("编辑用户")} onClick={() => setDialog({ user })}>
                          <Pencil size={15} />
                        </button>
                        <button type="button" className="btn btn-ghost btn-circle btn-sm h-8 w-8 text-base-content/40 hover:bg-error/10 hover:text-error" title={t("删除用户")} aria-label={t("删除用户")} disabled={busyId !== null} onClick={() => void removeUser(user.id)}>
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
        {data && <Pagination page={data.page} pages={data.pages} onChange={goPage} />}
      </Panel>
      {dialog && (
        <UserDialog
          token={token}
          user={dialog.user}
          onClose={() => setDialog(null)}
          onSaved={(message) => { setDialog(null); setNotice({ kind: 'success', message }); void reload() }}
        />
      )}
      {notice && <MessageDialog kind={notice.kind} message={notice.message} onClose={() => setNotice(null)} />}
    </>
  )
}
