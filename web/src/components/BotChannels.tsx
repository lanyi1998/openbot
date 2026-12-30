import { useEffect, useState } from 'react'
import { api, type BotChannel } from '../lib/api'
import { t } from '../lib/i18n'

const labels = {
  off: '未绑定', waiting: '等待扫码', scanned: '请在手机上确认', verify: '请输入手机上显示的数字',
  connected: '已连接', expired: '已失效，请重新绑定', paused: '已暂停',
}

function ChannelRow({ token, botId, initial }: { token: string; botId: string; initial: BotChannel }) {
  const [channel, setChannel] = useState(initial)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { status, qr } = channel
  const pending = status === 'waiting' || status === 'scanned'
  const linked = status === 'connected' || status === 'paused'

  useEffect(() => {
    if (busy || error || !pending) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      try {
        const next = await api.changeChannel(token, botId, channel, 'poll', '', controller.signal)
        if (!controller.signal.aborted) setChannel({ ...next, qr: next.status === 'waiting' ? qr : undefined })
      } catch {
        if (!controller.signal.aborted) setError(t('连接失败，请重试'))
      }
    }, 1500)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [channel, token, botId, busy, error, pending, qr])

  async function change(action: string) {
    setBusy(true)
    setError('')
    try {
      let target = channel
      if (action === 'bind' && target.id) {
        target = await api.changeChannel(token, botId, target, 'unbind')
        setChannel(target)
      }
      setChannel(await api.changeChannel(token, botId, target, action, code))
      setCode('')
    } catch (err) {
      setError(err instanceof Error ? err.message : t('连接失败，请重试'))
    } finally { setBusy(false) }
  }

  function button(action: string, label: string, disabled = false) {
    return <button type="button" disabled={busy || disabled} className="btn btn-sm btn-outline rounded-xl" onClick={() => void change(action)}>{t(label)}</button>
  }

  return (
    <div className="mt-2.5 rounded-xl border border-base-300 bg-base-100 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{t(channel.name)}</span>
        <span className="mr-auto text-xs text-base-content/60" role="status">{t(labels[status])}</span>
        {status === 'off' && button('bind', '扫码绑定')}
        {(status === 'expired' || (pending && !qr && status === 'waiting')) && button('bind', '重新绑定')}
        {status === 'connected' && button('pause', '暂停')}
        {status === 'paused' && button('resume', '恢复')}
        {channel.id && <button type="button" disabled={busy} className="btn btn-ghost btn-sm text-error" onClick={() => {
          if (!linked || window.confirm(t('解绑后将停止收发，并清除待发回复。确定解绑？'))) void change('unbind')
        }}>{linked ? t('解绑') : t('取消')}</button>}
      </div>
      {qr && <div className="mt-2 text-center">
        <img alt={t('绑定二维码')} className="mx-auto w-48 max-w-full" src={qr} />
        <p className="text-xs text-base-content/70">{t('请仅用本人账号扫码。绑定后可访问此 Bot 的对话、文件和工具。')}</p>
      </div>}
      {status === 'verify' && <div className="mt-2 flex items-center gap-2">
        <input className="input input-sm min-w-0 flex-1" aria-label={t('验证码')} inputMode="numeric" maxLength={16} value={code} onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); if (code && !busy) void change('poll') } }} onChange={e => setCode(e.target.value.replace(/\D/g, ''))} />
        {button('poll', '确认', !code)}
      </div>}
      {error && <p role="alert" className="mt-2 text-xs text-error">{error} {pending && <button type="button" className="link" onClick={() => setError('')}>{t('重试')}</button>}</p>}
    </div>
  )
}

export default function BotChannels({ botId, token }: { botId: string; token: string }) {
  const [channels, setChannels] = useState<BotChannel[]>([])
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let live = true
    api.botChannels(token, botId).then(list => { if (live) setChannels(list) }).catch(() => { if (live) setFailed(true) })
    return () => { live = false }
  }, [botId, token])
  return <section className="mt-5 border-t border-base-200 pt-4 text-sm">
    <h3 className="text-[13px] font-semibold text-base-content/65">{t('消息渠道')}</h3>
    {failed && <p className="text-error">{t('渠道加载失败')}</p>}
    {channels.map(channel => <ChannelRow key={channel.kind} token={token} botId={botId} initial={channel} />)}
  </section>
}
