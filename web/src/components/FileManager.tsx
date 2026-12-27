import { t } from '../lib/i18n'
import { ChevronRight, Download, Eye, FileText, Folder, FolderUp, Pencil, RefreshCw, Trash2, Upload, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { formatFileSize } from '../lib/format'
import type { BotFileEntry } from '../lib/types'
import MarkdownContent from './MarkdownContent'

export interface FileRoot {
  id: string
  label: string
  root: string
  description: string
}

interface FileManagerProps {
  roots: FileRoot[]
  load: (scope: string, path: string) => Promise<BotFileEntry[]>
  upload: (scope: string, path: string, files: File[], paths: string[]) => Promise<unknown>
  download: (scope: string, path: string) => Promise<Blob>
  save?: (scope: string, path: string, content: string) => Promise<unknown>
  remove: (scope: string, path: string) => Promise<unknown>
  emptyLabel?: (scope: string) => string
}

const maxUploadSize = 64 * 1024 * 1024
const maxPreviewRows = 200
const maxPreviewColumns = 50

function previewKind(name: string): 'image' | 'markdown' | 'csv' | null {
  const lower = name.toLowerCase()
  if (/\.(png|jpe?g|gif|webp|bmp|svg)$/.test(lower)) return 'image'
  if (/\.(md|markdown)$/.test(lower)) return 'markdown'
  if (/\.(csv|tsv)$/.test(lower)) return 'csv'
  return null
}

// 解析 CSV/TSV 的预览样本，遇到行数或列数上限即停止，避免大文件卡顿。
function parseDelimited(text: string, delimiter: string) {
  const rows: string[][] = []
  let row: string[] = []
  let cell = ''
  let quoted = false
  for (let i = 0; i < text.length && rows.length < maxPreviewRows; i++) {
    const char = text[i]
    if (quoted) {
      if (char !== '"') cell += char
      else if (text[i + 1] === '"') { cell += '"'; i++ }
      else quoted = false
      continue
    }
    if (char === '"') { quoted = true; continue }
    if (char === delimiter) {
      if (row.length < maxPreviewColumns) row.push(cell)
      cell = ''
      continue
    }
    if (char === '\n' || char === '\r') {
      if (char === '\r' && text[i + 1] === '\n') i++
      if (row.length < maxPreviewColumns) row.push(cell)
      rows.push(row)
      row = []
      cell = ''
      continue
    }
    cell += char
  }
  if (cell !== '' || row.length) {
    if (row.length < maxPreviewColumns) row.push(cell)
    rows.push(row)
  }
  return rows
}

export default function FileManager({ roots, load: loadFiles, upload: uploadFiles, download: downloadFile, save: saveFile, remove: removeFile, emptyLabel }: FileManagerProps) {
  const [scope, setScope] = useState(roots[0]?.id ?? '')
  const [path, setPath] = useState('')
  const [entries, setEntries] = useState<BotFileEntry[]>([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [downloading, setDownloading] = useState('')
  const [deleting, setDeleting] = useState('')
  const [error, setError] = useState('')
  const [preview, setPreview] = useState<{ entry: BotFileEntry; kind: 'image' | 'markdown' | 'csv'; url?: string; text?: string; rows?: string[][]; loading: boolean; error: string } | null>(null)
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')
  const previewUrlRef = useRef('')
  const fileInputRef = useRef<HTMLInputElement>(null)
  const folderInputRef = useRef<HTMLInputElement>(null)
  const loadFilesRef = useRef(loadFiles)

  useEffect(() => {
    const input = folderInputRef.current
    if (input) input.setAttribute('webkitdirectory', '')
  }, [])

  useEffect(() => {
    loadFilesRef.current = loadFiles
  }, [loadFiles])

  const load = useCallback(async (silent = false) => {
    if (!scope) return
    if (silent) setRefreshing(true)
    else setLoading(true)
    try {
      const list = await loadFilesRef.current(scope, path)
      setEntries(list)
      setError('')
    } catch (err) {
      setError(err instanceof Error ? err.message : t('无法加载文件列表'))
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }, [scope, path])

  useEffect(() => { void load() }, [load])

  useEffect(() => {
    if (!preview) return
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') closePreview() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [preview])

  function releasePreviewUrl() {
    if (previewUrlRef.current) {
      URL.revokeObjectURL(previewUrlRef.current)
      previewUrlRef.current = ''
    }
  }

  useEffect(() => () => releasePreviewUrl(), [])

  function resetEditing() {
    setEditing(false)
    setDraft('')
    setSaveError('')
  }

  function closePreview() {
    releasePreviewUrl()
    resetEditing()
    setPreview(null)
  }

  async function openPreview(entry: BotFileEntry, edit = false) {
    const kind = previewKind(entry.name)
    if (!kind || !scope) return
    closePreview()
    resetEditing()
    setPreview({ entry, kind, loading: true, error: '' })
    try {
      const blob = await downloadFile(scope, entry.path)
      if (kind === 'image') {
        const url = URL.createObjectURL(blob)
        previewUrlRef.current = url
        setPreview((current) => current && current.entry.path === entry.path ? { ...current, url, loading: false } : current)
      } else if (kind === 'csv') {
        const text = (await blob.text()).replace(/^\uFEFF/, '')
        const rows = parseDelimited(text, entry.name.toLowerCase().endsWith('.tsv') ? '\t' : ',')
        setPreview((current) => current && current.entry.path === entry.path ? { ...current, rows, loading: false } : current)
      } else {
        const text = await blob.text()
        setDraft(text)
        setEditing(edit && kind === 'markdown')
        setPreview((current) => current && current.entry.path === entry.path ? { ...current, text, loading: false } : current)
      }
    } catch (err) {
      setPreview((current) => current && current.entry.path === entry.path ? { ...current, loading: false, error: err instanceof Error ? err.message : t('无法预览文件') } : current)
    }
  }

  const currentRoot = roots.find((item) => item.id === scope) ?? roots[0]
  const crumbs = useMemo(() => {
    const result: { label: string; path: string }[] = [{ label: t('根目录'), path: '' }]
    let current = ''
    for (const part of path.split('/').filter(Boolean)) {
      current = current ? `${current}/${part}` : part
      result.push({ label: part, path: current })
    }
    return result
  }, [path])

  function switchScope(next: string) {
    if (next === scope) return
    setScope(next)
    setPath('')
    setEntries([])
    setError('')
  }

  async function upload(selected: File[]) {
    if (!selected.length || uploading || !scope) return
    if (selected.length > 100) { setError(t('单次最多上传 100 个文件')); return }
    if (selected.reduce((sum, file) => sum + file.size, 0) > maxUploadSize) { setError(t('单次上传文件总大小不能超过 64 MB')); return }
    setUploading(true)
    setError('')
    try {
      const paths = selected.map((file) => file.webkitRelativePath || file.name)
      await uploadFiles(scope, path, selected, paths)
      await load(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('上传失败，请重试'))
    } finally {
      setUploading(false)
    }
  }

  async function saveMarkdown() {
    if (!preview || !saveFile || saving) return
    setSaving(true)
    setSaveError('')
    try {
      await saveFile(scope, preview.entry.path, draft)
      setPreview((current) => current ? { ...current, text: draft } : current)
      resetEditing()
      await load(true)
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : t('保存文件失败'))
    } finally {
      setSaving(false)
    }
  }

  async function download(entry: BotFileEntry) {
    if (downloading || !scope) return
    setDownloading(entry.path)
    setError('')
    try {
      const blob = await downloadFile(scope, entry.path)
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = entry.name
      document.body.appendChild(link)
      link.click()
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('下载失败，请重试'))
    } finally {
      setDownloading('')
    }
  }

  async function remove(entry: BotFileEntry) {
    if (deleting || !scope) return
    if (!window.confirm(entry.directory ? t("删除文件夹 {0} 及其所有内容？", entry.name) : t("删除文件 {0}？", entry.name))) return
    setDeleting(entry.path)
    setError('')
    try {
      await removeFile(scope, entry.path)
      await load(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('删除失败，请重试'))
    } finally {
      setDeleting('')
    }
  }

  if (!currentRoot) return null
  return (
    <div>
      {roots.length > 1 && <div className="flex gap-1 rounded-xl bg-base-200 p-1" role="tablist" aria-label={t("文件范围")}>
        {roots.map((item) => <button key={item.id} type="button" role="tab" aria-selected={scope === item.id} className={`btn h-8 min-h-0 flex-1 rounded-lg border-0 px-2 text-xs shadow-none ${scope === item.id ? 'bg-white text-base-content shadow-sm' : 'bg-transparent text-base-content/55 hover:bg-white/50'}`} onClick={() => switchScope(item.id)}>{item.label}</button>)}
      </div>}
      <p className="mt-2 text-[11px] leading-5 text-base-content/45">{currentRoot.root}{currentRoot.description ? ` · ${currentRoot.description}` : ''}</p>
      <div className="mt-2 flex items-center gap-1.5">
        <div className="flex min-w-0 flex-1 items-center gap-0.5 overflow-hidden text-xs text-base-content/60">
          {crumbs.map((crumb, index) => <span key={crumb.path || 'root'} className="flex min-w-0 items-center gap-0.5">
            {index > 0 && <ChevronRight size={12} className="shrink-0 text-base-content/30" />}
            <button type="button" className={`truncate rounded px-1 py-0.5 hover:bg-base-200 ${index === crumbs.length - 1 ? 'font-medium text-base-content/80' : ''}`} onClick={() => setPath(crumb.path)}>{crumb.label}</button>
          </span>)}
        </div>
        <input ref={fileInputRef} type="file" multiple className="hidden" aria-label={t("选择要上传的文件")} onChange={(event) => { const files = Array.from(event.target.files ?? []); event.target.value = ''; void upload(files) }} />
        <input ref={folderInputRef} type="file" multiple className="hidden" aria-label={t("选择要上传的文件夹")} onChange={(event) => { const files = Array.from(event.target.files ?? []); event.target.value = ''; void upload(files) }} />
        <button type="button" className="btn btn-ghost btn-xs h-7 min-h-0 rounded-lg border border-base-300 bg-white px-2 text-base-content/70" disabled={refreshing} onClick={() => void load(true)} title={t("刷新文件")} aria-label={t("刷新文件")}><RefreshCw size={13} className={refreshing ? 'animate-spin' : ''} /></button>
        <button type="button" className="btn btn-ghost btn-xs h-7 min-h-0 rounded-lg border border-base-300 bg-white px-2 text-[11px] text-base-content/70" disabled={uploading} onClick={() => fileInputRef.current?.click()} title={t("上传文件")} aria-label={t("上传文件")}>{uploading ? <span className="loading loading-spinner loading-xs" /> : <Upload size={13} />}{t("上传")}</button>
        <button type="button" className="btn btn-ghost btn-xs h-7 min-h-0 rounded-lg border border-base-300 bg-white px-2 text-base-content/70" disabled={uploading} onClick={() => folderInputRef.current?.click()} title={t("上传文件夹")} aria-label={t("上传文件夹")}><FolderUp size={13} /></button>
      </div>
      {error && <div className="mt-2 rounded-xl border border-error/30 bg-error/5 px-3 py-2 text-xs text-error" role="alert">{error}</div>}
      {loading ? <div className="flex items-center justify-center gap-2 py-6 text-sm text-base-content/50"><span className="loading loading-spinner loading-xs" />{t("加载中…")}</div>
        : entries.length === 0 ? <div className="mt-2 rounded-xl border border-dashed border-base-300 px-3 py-6 text-center text-xs leading-5 text-base-content/45">
          <Folder size={22} strokeWidth={1.6} className="mx-auto mb-1.5 text-base-content/30" />
          {emptyLabel ? emptyLabel(scope) : t('当前目录为空')}
        </div>
        : <ul className="mt-2 divide-y divide-base-200/70 rounded-xl border border-base-200 bg-white">
          {entries.map((entry) => <li key={entry.path}>
            {entry.directory ? <div className="flex items-center gap-1 pr-1">
              <button type="button" className="flex min-w-0 flex-1 items-center gap-2 px-2.5 py-2 text-left hover:bg-base-200/50" onClick={() => setPath(entry.path)}>
                <Folder size={15} className="shrink-0 text-primary" strokeWidth={1.8} />
                <span className="min-w-0 flex-1 truncate text-[13px]">{entry.name}</span>
                <ChevronRight size={13} className="shrink-0 text-base-content/35" />
              </button>
              <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/45 hover:text-error" disabled={!!deleting} onClick={() => void remove(entry)} title={t("删除 {0}", entry.name)} aria-label={t("删除 {0}", entry.name)}>{deleting === entry.path ? <span className="loading loading-spinner loading-xs" /> : <Trash2 size={13} />}</button>
            </div> : <div className="flex items-center gap-2 px-2.5 py-2">
              <FileText size={15} className="shrink-0 text-base-content/45" strokeWidth={1.8} />
              <span className="min-w-0 flex-1">
                {previewKind(entry.name) ? <button type="button" className="block max-w-full truncate text-left text-[13px] hover:text-primary hover:underline" onClick={() => void openPreview(entry)} title={t("预览 {0}", entry.name)}>{entry.name}</button>
                  : <span className="block truncate text-[13px]">{entry.name}</span>}
                <span className="block text-[11px] text-base-content/45">{formatFileSize(entry.size ?? 0)}</span>
              </span>
              {previewKind(entry.name) === 'markdown' && saveFile && <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/50" onClick={() => void openPreview(entry, true)} title={t("编辑文件")} aria-label={t("编辑文件")}><Pencil size={14} /></button>}
              {previewKind(entry.name) && <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/50" onClick={() => void openPreview(entry)} title={t("预览 {0}", entry.name)} aria-label={t("预览 {0}", entry.name)}><Eye size={14} /></button>}
              <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/50" disabled={!!downloading} onClick={() => void download(entry)} title={t("下载 {0}", entry.name)} aria-label={t("下载 {0}", entry.name)}>{downloading === entry.path ? <span className="loading loading-spinner loading-xs" /> : <Download size={14} />}</button>
              <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/45 hover:text-error" disabled={!!deleting} onClick={() => void remove(entry)} title={t("删除 {0}", entry.name)} aria-label={t("删除 {0}", entry.name)}>{deleting === entry.path ? <span className="loading loading-spinner loading-xs" /> : <Trash2 size={13} />}</button>
            </div>}
          </li>)}
        </ul>}
      {preview && <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4" role="dialog" aria-modal="true" aria-label={preview.entry.name} onClick={closePreview}>
        <div className="flex max-h-[90vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl bg-white shadow-2xl" onClick={(event) => event.stopPropagation()}>
          <header className="flex items-center gap-2 border-b border-base-200 px-4 py-3">
            <span className="min-w-0 flex-1 truncate text-sm font-medium">{preview.entry.name}</span>
            {preview.kind === 'markdown' && saveFile && !preview.loading && !preview.error && (editing ? <>
              <button type="button" className="btn btn-ghost btn-xs rounded-lg text-base-content/60" disabled={saving} onClick={() => { resetEditing(); setDraft(preview.text ?? '') }}>{t("取消")}</button>
              <button type="button" className="btn btn-primary btn-xs rounded-lg" disabled={saving || draft === (preview.text ?? '')} onClick={() => void saveMarkdown()}>{saving ? t('保存中…') : t('保存')}</button>
            </> : <button type="button" className="btn btn-ghost btn-xs rounded-lg text-base-content/60" onClick={() => { setDraft(preview.text ?? ''); setSaveError(''); setEditing(true) }} title={t("编辑文件")} aria-label={t("编辑文件")}><Pencil size={14} /></button>)}
            <button type="button" className="btn btn-ghost btn-xs rounded-lg text-base-content/60" disabled={!!downloading} onClick={() => void download(preview.entry)} title={t("下载")} aria-label={t("下载")}><Download size={14} /></button>
            <button type="button" className="btn btn-ghost btn-xs btn-circle text-base-content/60" onClick={closePreview} title={t("关闭预览")} aria-label={t("关闭预览")}><X size={16} /></button>
          </header>
          <div className="min-h-0 flex-1 overflow-auto bg-[#fafafa] p-4">
            {preview.loading ? <div className="flex items-center justify-center gap-2 py-10 text-sm text-base-content/50"><span className="loading loading-spinner loading-sm" />{t("加载中…")}</div>
              : preview.error ? <div className="py-10 text-center text-sm text-error">{preview.error}</div>
                : preview.kind === 'image' && preview.url ? <div className="flex min-h-full items-center justify-center"><img src={preview.url} alt={preview.entry.name} className="max-h-[70vh] max-w-full rounded-lg object-contain" /></div>
                  : preview.kind === 'markdown' && preview.text !== undefined ? (editing ? <div>
                    <textarea value={draft} onChange={(event) => setDraft(event.target.value)} aria-label={t("编辑文件")} spellCheck={false} className="min-h-[50vh] w-full resize-y rounded-xl border border-base-200 bg-white p-4 font-mono text-xs leading-relaxed outline-none focus:border-base-300" />
                    {saveError && <p className="mt-2 rounded-xl bg-error/10 px-3 py-2 text-xs text-error" role="alert">{saveError}</p>}
                  </div> : <div className="mx-auto max-w-2xl rounded-xl border border-base-200 bg-white px-5 py-4"><MarkdownContent content={preview.text} /></div>)
                    : preview.kind === 'csv' && preview.rows ? (preview.rows.length === 0 ? <div className="py-10 text-center text-sm text-base-content/50">{t('文件为空')}</div> : <div>
                      <div className="overflow-auto rounded-xl border border-base-200 bg-white">
                        <table className="min-w-full border-collapse text-left text-xs">
                          <thead>
                            <tr>{preview.rows[0]?.map((cell, index) => <th key={index} scope="col" className="sticky top-0 whitespace-nowrap border-b border-base-200 bg-white px-2.5 py-1.5 font-medium text-base-content/70">{cell || `#${index + 1}`}</th>)}</tr>
                          </thead>
                          <tbody>
                            {preview.rows.slice(1).map((row, index) => <tr key={index} className="border-b border-base-200/60 last:border-0">
                              {row.map((cell, column) => <td key={column} className="max-w-[240px] truncate border-r border-base-200/60 px-2.5 py-1.5 last:border-0" title={cell}>{cell}</td>)}
                            </tr>)}
                          </tbody>
                        </table>
                      </div>
                      <p className="mt-2 text-right text-[11px] text-base-content/45">{t('仅预览前 {0} 行、{1} 列', maxPreviewRows, maxPreviewColumns)}</p>
                    </div>)
                      : null}
          </div>
        </div>
      </div>}
    </div>
  )
}
