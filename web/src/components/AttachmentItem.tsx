import { t } from '../lib/i18n'
import { Download, FileText, Image as ImageIcon, X } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { acquireAttachmentPreview, cachedAttachmentPreview } from '../lib/attachmentPreview'
import { formatFileSize } from '../lib/format'
import type { Attachment } from '../lib/types'
import { useChatStore } from '../store/chatStore'

const rasterTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

export function isImageAttachment(file: Attachment) {
  return rasterTypes.has(file.contentType ?? '')
}

export default function AttachmentItem({ file, botId, groupId, onNotify, onMediaLoad }: {
  file: Attachment
  botId?: string
  groupId?: string
  onNotify: (message: string) => void
  onMediaLoad: () => void
}) {
  const token = useChatStore((state) => state.session?.token)
  const ref = useRef<HTMLDivElement>(null)
  const scope = groupId ? `group:${groupId}` : `bot:${botId ?? ''}`
  const image = rasterTypes.has(file.contentType ?? '')
  const [visible, setVisible] = useState(() => !!file.localUrl || !!cachedAttachmentPreview(token, scope, file.id))
  const [preview, setPreview] = useState<string | null>(() => file.localUrl ?? cachedAttachmentPreview(token, scope, file.id))
  const [failed, setFailed] = useState(false)
  const [downloading, setDownloading] = useState(false)
  const [viewer, setViewer] = useState(false)

  useEffect(() => {
    if (!viewer) return
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setViewer(false) }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [viewer])

  useEffect(() => {
    if (!image || visible || !ref.current) return
    if (typeof IntersectionObserver === 'undefined') { setVisible(true); return }
    const observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting) {
        setVisible(true)
        observer.disconnect()
      }
    }, { rootMargin: '280px' })
    observer.observe(ref.current)
    return () => observer.disconnect()
  }, [image, visible])

  useLayoutEffect(() => {
    if (!image || !visible || !token) { setPreview(null); return }
    if (file.localUrl) {
      setPreview(file.localUrl)
      setFailed(false)
      return
    }
    const entry = acquireAttachmentPreview(token, scope, file.id, (signal) => groupId
      ? api.groupAttachment(token, groupId, file.id, true, signal)
      : api.attachment(token, botId ?? '', file.id, true, signal))
    let released = false
    setPreview(entry.url)
    setFailed(false)
    void entry.promise.then((url) => {
      if (!released) setPreview(url)
    }).catch(() => {
      if (!released) setFailed(true)
    })
    return () => {
      released = true
      entry.release()
    }
  }, [image, visible, token, botId, groupId, scope, file.id, file.localUrl])

  async function download() {
    if (!token || downloading) return
    setDownloading(true)
    try {
      const url = file.localUrl ?? URL.createObjectURL(groupId ? await api.groupAttachment(token, groupId, file.id) : await api.attachment(token, botId ?? '', file.id))
      const link = document.createElement('a')
      link.href = url
      link.download = file.name
      document.body.appendChild(link)
      link.click()
      link.remove()
      if (!file.localUrl) window.setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (error) {
      onNotify(error instanceof Error ? error.message : t('文件下载失败'))
    } finally {
      setDownloading(false)
    }
  }

  return (
    <div ref={ref} className={image ? 'message-image-attachment' : 'message-file-attachment'}>
      {image && (
        <button type="button" className="attachment-preview" onClick={() => { if (preview && !failed) setViewer(true) }} aria-label={t("放大查看 {0}", file.name)} title={preview && !failed ? t('点击放大查看') : undefined}>
          {preview && !failed ? <img src={preview} alt={file.name} onLoad={onMediaLoad} onError={() => setFailed(true)} /> : <div className="attachment-placeholder"><ImageIcon size={24} strokeWidth={1.5} /><span className="text-xs">{failed ? t('无法预览图片') : t('图片')}</span></div>}
        </button>
      )}
      {viewer && preview && <div className="attachment-viewer" role="dialog" aria-modal="true" aria-label={t("图片预览")} onClick={() => setViewer(false)}>
        <div className="attachment-viewer-actions">
          <button type="button" onClick={(event) => { event.stopPropagation(); void download() }} disabled={downloading} aria-label={t("下载图片")} title={t("下载图片")}><Download size={20} /></button>
          <button type="button" onClick={(event) => { event.stopPropagation(); setViewer(false) }} aria-label={t("关闭预览")} title={t("关闭预览")}><X size={20} /></button>
        </div>
        <img src={preview} alt={file.name} onClick={(event) => event.stopPropagation()} />
      </div>}
      {!image && <button type="button" className="attachment-message w-full text-left" onClick={() => void download()} disabled={downloading} title={t("下载 {0}", file.name)} aria-label={t("下载 {0}", file.name)}>
        <FileText size={20} className="shrink-0" strokeWidth={1.7} />
        <span className="min-w-0 flex-1"><span className="truncate block max-w-[220px] font-medium">{file.name}</span><span className="block text-[11px] opacity-65">{formatFileSize(file.size)}</span></span>
        <Download size={17} className="shrink-0" strokeWidth={1.8} />
      </button>}
    </div>
  )
}
