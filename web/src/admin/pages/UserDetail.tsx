import { t } from '../../lib/i18n'
import { Link, useParams } from 'react-router-dom'
import { ArrowLeft, Bot as BotIcon } from 'lucide-react'
import { adminApi } from '../api'
import { useAdminStore } from '../store'
import { Alert, CardHeader, EmptyState, LoadingState, PageHeader, Panel, StatusPill, UserAvatar, formatCount, formatDateTime, formatTokens, useAdminLoad } from '../ui'

function botState(bot: { deleting: boolean; deleted?: boolean; running: number; queued: number }) {
  if (bot.deleted) return <span className="rounded-full bg-base-200 px-2.5 py-1 text-xs font-medium text-base-content/55">{t("已删除")}</span>
  if (bot.deleting) return <span className="rounded-full bg-warning/10 px-2.5 py-1 text-xs font-medium text-warning">{t("删除中")}</span>
  if (bot.running > 0) return <span className="rounded-full bg-info/10 px-2.5 py-1 text-xs font-medium text-info">{t("运行中")}</span>
  if (bot.queued > 0) return <span className="rounded-full bg-warning/10 px-2.5 py-1 text-xs font-medium text-warning">{t("排队中")}</span>
  return <span className="rounded-full bg-base-200 px-2.5 py-1 text-xs font-medium text-base-content/55">{t("空闲")}</span>
}

function MetaItem({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <div className="text-[11px] font-medium uppercase tracking-wider text-base-content/40">{label}</div>
      <div className="mt-1.5 text-sm">{value}</div>
    </div>
  )
}

export default function UserDetail() {
  const token = useAdminStore((state) => state.session!.token)
  const { id = '' } = useParams()
  const { data: user, loading, error } = useAdminLoad(() => adminApi.user(token, id), [token, id])

  return (
    <>
      <div className="mb-4">
        <Link to="/users" className="inline-flex items-center gap-1.5 text-sm font-medium text-base-content/55 transition-colors hover:text-base-content">
          <ArrowLeft size={15} />{t("返回用户列表")}</Link>
      </div>
      <PageHeader
        title={t("用户详情")}
        description={user ? t("{0} 的账号信息与 Bot 用量", user.username || t("用户 #{0}", user.id)) : t('用户 Bot 使用情况')}
      />
      <Alert>{error}</Alert>
      {loading && !user ? <LoadingState /> : user && (
        <div className="grid gap-6">
          <Panel className="p-6">
            <div className="flex flex-wrap items-start justify-between gap-5">
              <div className="flex items-center gap-4">
                <UserAvatar name={user.username || user.email} id={user.id} size="lg" />
                <div>
                  <div className="flex flex-wrap items-center gap-2.5">
                    <h2 className="text-xl font-semibold tracking-tight">{user.username || t("用户 #{0}", user.id)}</h2>
                    <span className="font-mono text-xs text-base-content/35">#{user.id}</span>
                    <StatusPill active={!user.isDelete} />
                  </div>
                  <p className="mt-1.5 break-all text-sm text-base-content/55">{user.email}</p>
                </div>
              </div>
              <div className="flex flex-wrap gap-2">
                <span className="rounded-lg border border-base-300/70 bg-base-200/30 px-3 py-1.5 text-xs font-medium text-base-content/60">{user.botCount} {t("个 Bot")}</span>
                <span className="rounded-lg border border-base-300/70 bg-base-200/30 px-3 py-1.5 text-xs font-medium text-base-content/60" title={t("{0} Token", formatCount(user.inputTokens))}>{t("输入")} {formatTokens(user.inputTokens)} Token</span>
                <span className="rounded-lg border border-base-300/70 bg-base-200/30 px-3 py-1.5 text-xs font-medium text-base-content/60" title={t("{0} Token", formatCount(user.outputTokens))}>{t("输出")} {formatTokens(user.outputTokens)} Token</span>
              </div>
            </div>
            <div className="mt-6 grid gap-5 border-t border-base-300/70 pt-5 sm:grid-cols-2 lg:grid-cols-4">
              <MetaItem label={t("昵称")} value={user.nickname || '—'} />
              <MetaItem label={t("注册时间")} value={formatDateTime(user.createdAt)} />
              <MetaItem label={t("任务队列")} value={t("{0} 排队 · {1} 运行", user.queued, user.running)} />
              <MetaItem label={t("总任务")} value={formatCount(user.totalRuns)} />
            </div>
          </Panel>
          <Panel>
            <CardHeader title="Bots" description={t("每个 Bot 的当前状态、运行次数与 Token 用量")} />
            {!user.bots.length ? <EmptyState icon={<BotIcon size={28} />}>{t("该用户暂无 Bot")}</EmptyState> : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="whitespace-nowrap border-y border-base-300/70 bg-base-200/30 text-left text-[11px] font-medium uppercase tracking-wider text-base-content/45">
                      <th scope="col" className="py-3 pl-6 pr-4">Bot</th>
                      <th scope="col" className="px-4 py-3">{t("状态")}</th>
                      <th scope="col" className="px-4 py-3 text-right">{t("总任务")}</th>
                      <th scope="col" className="px-4 py-3 text-right">{t("Token 用量")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {user.bots.map((bot) => (
                      <tr key={bot.deleted ? 'deleted-bots' : bot.botId} className="transition-colors hover:bg-base-200/30">
                        <td className="py-4 pl-6 pr-4">
                          <div className="flex items-center gap-3">
                            <span className={`grid size-9 shrink-0 place-items-center rounded-xl ${bot.deleted ? 'bg-base-200/60 text-base-content/35' : 'bg-base-200 text-base-content/55'}`}><BotIcon size={16} /></span>
                            <div className="min-w-0">
                              <div className="font-medium leading-tight">{bot.name}</div>
                              {bot.deleted ? (
                                <div className="mt-1 text-[11px] text-base-content/40">{t("共")} {bot.deletedCount ?? 1} {t("个已删除的 Bot")}</div>
                              ) : (
                                <div className="mt-1 break-all font-mono text-[11px] text-base-content/40">{bot.botId}</div>
                              )}
                            </div>
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-4 py-4">{botState(bot)}</td>
                        <td className="whitespace-nowrap px-4 py-4 text-right tabular-nums">
                          <div className="font-medium">{formatCount(bot.totalRuns)}</div>
                          {bot.queued + bot.running > 0 && <div className="mt-1 text-xs text-base-content/45">{bot.queued} {t("排队 ·")} {bot.running} {t("运行")}</div>}
                        </td>
                        <td className="whitespace-nowrap px-4 py-4 text-right tabular-nums">
                          <div className="flex items-baseline justify-end gap-2">
                            <span className="text-[11px] text-base-content/40">{t("入")}</span>
                            <span className="font-medium" title={formatCount(bot.inputTokens)}>{formatTokens(bot.inputTokens)}</span>
                          </div>
                          <div className="mt-1 flex items-baseline justify-end gap-2">
                            <span className="text-[11px] text-base-content/40">{t("出")}</span>
                            <span className="text-base-content/60" title={formatCount(bot.outputTokens)}>{formatTokens(bot.outputTokens)}</span>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>
        </div>
      )}
    </>
  )
}
