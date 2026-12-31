import { useEffect, useState } from 'react'
import { api, type BotChannel } from '../lib/api'
import { t } from '../lib/i18n'

const labels = {
  off: '未绑定', waiting: '等待扫码', scanned: '请在手机上确认', verify: '请输入手机上显示的数字',
  confirm: '请核对账号', connected: '已连接', expired: '已失效，请重新绑定', paused: '已暂停',
}

function ChannelRow({ token, botId, initial }: { token: string; botId: string; initial: BotChannel }) {
  const [channel, setChannel] = useState(initial)
  const [code, setCode] = useState('')
  const [expanded, setExpanded] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { status, qr, step = {} } = channel
  const start = status === 'off' || status === 'expired'
  const linked = status === 'connected' || status === 'paused'
  const polling = step.poll
  const challenge = !linked && (!start || expanded)
  const actionLabel = step.action || '绑定'

  useEffect(() => {
    if (busy || error || !polling) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      try {
        const next = await api.changeChannel(token, botId, channel, 'poll', '', controller.signal)
        if (controller.signal.aborted) return
        if (next.error) setError(t(next.error))
        else setChannel({ ...next, qr: next.status === 'waiting' ? qr : undefined })
      } catch {
        if (!controller.signal.aborted) setError(t('连接失败，请重试'))
      }
    }, 1500)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [channel, token, botId, busy, error, polling, qr])

  async function change(action: string) {
    if (busy) return
    setBusy(true)
    setError('')
    const value = step.input === 'confirm' ? 'confirm' : code
    setCode('')
    try {
      let target = channel
      if (action === 'bind' && target.id) {
        target = await api.changeChannel(token, botId, target, 'unbind')
        setChannel(target)
      }
      const next = await api.changeChannel(token, botId, target, action, value)
      if (next.error) setError(t(next.error))
      else {
        setChannel(next)
        setExpanded(false)
      }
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
        <span className="mr-auto text-xs text-base-content/60" role="status">{t(polling && step.action ? step.action : labels[status])}</span>
        {start && step.input && !expanded && <button type="button" className="btn btn-sm btn-outline rounded-xl" onClick={() => setExpanded(true)}>{t(status === 'off' ? actionLabel : '重新绑定')}</button>}
        {start && !step.input && button('bind', status === 'off' ? actionLabel : '重新绑定')}
        {status === 'waiting' && !qr && !step.link && button('bind', '重新绑定')}
        {status === 'connected' && button('pause', '暂停')}
        {status === 'paused' && button('resume', '恢复')}
        {(channel.id || expanded) && <button type="button" disabled={busy} className="btn btn-ghost btn-sm text-error" onClick={() => {
          if (!channel.id) { setCode(''); setError(''); setExpanded(false); return }
          if (!linked || window.confirm(t('解绑后将停止收发，并清除待发回复。确定解绑？'))) void change('unbind')
        }}>{linked ? t('解绑') : t('取消')}</button>}
      </div>
      {qr && <img alt={t('绑定二维码')} className="mx-auto mt-2 w-48 max-w-full" src={qr} />}
      {challenge && step.help && <p className="mt-2 text-xs leading-5 text-base-content/70">{t(step.help)}</p>}
      {challenge && step.detail && <p dir="auto" className="mt-2 break-all font-medium">{step.detail}</p>}
      {challenge && step.link?.startsWith('https://') && <a className="link link-primary mt-2 inline-block" href={step.link} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">{t(step.linkLabel || '打开链接')} ↗</a>}
      {challenge && step.input && <div className="mt-3 flex items-center gap-2">
        {step.input !== 'confirm' && <input
          className="input input-sm min-w-0 flex-1" disabled={busy}
          type={step.input === 'secret' ? 'password' : 'text'} autoComplete="off" spellCheck={false}
          aria-label={t(step.label || '验证码')}
          placeholder={t(step.label || '验证码')}
          inputMode={step.input === 'digits' ? 'numeric' : 'text'} maxLength={step.input === 'digits' ? 16 : 512}
          value={code} onChange={e => setCode(step.input === 'digits' ? e.target.value.replace(/\D/g, '') : e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); if (code.trim()) void change(start ? 'bind' : 'poll') } }}
        />}
        {button(start ? 'bind' : 'poll', actionLabel, step.input !== 'confirm' && !code.trim())}
      </div>}
      {error && <p role="alert" className="mt-2 text-xs text-error">{error} {polling && <button type="button" className="link" onClick={() => setError('')}>{t('重试')}</button>}</p>}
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
