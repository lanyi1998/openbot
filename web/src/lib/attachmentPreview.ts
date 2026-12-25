const maxCachedBytes = 64 * 1024 * 1024
const maxCachedPreviews = 64

interface PreviewEntry {
  controller: AbortController
  promise: Promise<string>
  url: string | null
  size: number
  users: number
}

const previews = new Map<string, PreviewEntry>()
let activeToken: string | undefined

function removePreview(key: string, entry: PreviewEntry) {
  previews.delete(key)
  entry.controller.abort()
  if (entry.url) URL.revokeObjectURL(entry.url)
}

function trimPreviews() {
  let bytes = 0
  for (const entry of previews.values()) bytes += entry.size
  for (const [key, entry] of previews) {
    if (bytes <= maxCachedBytes && previews.size <= maxCachedPreviews) break
    if (entry.users > 0) continue
    bytes -= entry.size
    removePreview(key, entry)
  }
}

export function clearAttachmentPreviews() {
  for (const [key, entry] of previews) removePreview(key, entry)
  activeToken = undefined
}

export function cachedAttachmentPreview(token: string | undefined, scope: string, fileId: string) {
  return token && token === activeToken ? previews.get(`${scope}/${fileId}`)?.url ?? null : null
}

export function acquireAttachmentPreview(token: string, scope: string, fileId: string, load: (signal: AbortSignal) => Promise<Blob>) {
  if (token !== activeToken) {
    clearAttachmentPreviews()
    activeToken = token
  }
  const key = `${scope}/${fileId}`
  let entry = previews.get(key)
  if (entry) {
    previews.delete(key)
  } else {
    const controller = new AbortController()
    const created: PreviewEntry = {
      controller,
      url: null,
      size: 0,
      users: 0,
      promise: load(controller.signal).then((blob) => {
        if (controller.signal.aborted) throw new DOMException('Aborted', 'AbortError')
        created.url = URL.createObjectURL(blob)
        created.size = blob.size
        trimPreviews()
        return created.url
      }).catch((error) => {
        if (previews.get(key) === created) previews.delete(key)
        throw error
      }),
    }
    entry = created
  }
  const acquired = entry
  acquired.users++
  previews.set(key, acquired)
  trimPreviews()
  return {
    url: acquired.url,
    promise: acquired.promise,
    release: () => {
      acquired.users--
      trimPreviews()
    },
  }
}
