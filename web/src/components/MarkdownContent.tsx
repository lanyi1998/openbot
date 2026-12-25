import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { Components } from 'react-markdown'

interface AstNode {
  type: string
  value?: string
  url?: string
  children?: AstNode[]
}

function escapeRegExp(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function mentionMatcher(names: string[]) {
  const unique = [...new Set(names.map((name) => name.trim()).filter(Boolean))]
  if (!unique.length) return null
  unique.sort((a, b) => b.length - a.length)
  return new RegExp(`(^|[^A-Za-z0-9._%+/\\-])@(${unique.map(escapeRegExp).join('|')})`, 'giu')
}

function transformMentions(children: AstNode[], matcher: RegExp | null): AstNode[] {
  if (!matcher) return children
  const result: AstNode[] = []
  for (const child of children) {
    if (child.type !== 'text' || typeof child.value !== 'string') {
      result.push(child)
      continue
    }
    const value = child.value
    let cursor = 0
    let changed = false
    const parts: AstNode[] = []
    matcher.lastIndex = 0
    for (const match of value.matchAll(matcher)) {
      const index = match.index ?? 0
      const prefix = match[1] ?? ''
      const name = match[2]
      if (!name) continue
      const before = value.slice(cursor, index) + prefix
      if (before) parts.push({ type: 'text', value: before })
      parts.push({ type: 'link', url: `#mention-${encodeURIComponent(name)}`, children: [{ type: 'text', value: `@${name}` }] })
      cursor = index + match[0].length
      changed = true
    }
    if (!changed) {
      result.push(child)
      continue
    }
    if (cursor < value.length) parts.push({ type: 'text', value: value.slice(cursor) })
    result.push(...parts)
  }
  return result
}

const blockTypes = new Set(['root', 'list', 'table', 'tableRow', 'blockquote', 'listItem'])

function walk(node: AstNode, matcher: RegExp | null) {
  if (!node.children || node.type === 'link' || node.type === 'linkReference' || node.type === 'definition') return
  if (!blockTypes.has(node.type)) {
    node.children = transformMentions(node.children, matcher)
    return
  }
  for (const child of node.children) walk(child, matcher)
}

function remarkMentions(mentions: string[] = []) {
  return (tree: AstNode) => walk(tree, mentionMatcher(mentions))
}

const components: Components = {
  a({ href, children }) {
    if (href?.startsWith('#mention-')) return <span className="message-mention">{children}</span>
    return <a href={href}>{children}</a>
  },
}

export default function MarkdownContent({ content, mentions = [] }: { content: string; mentions?: string[] }) {
  const key = mentions.join('\u0000')
  return <div className="markdown-content"><Markdown key={key} remarkPlugins={[remarkGfm, [remarkMentions, mentions]]} components={components}>{content}</Markdown></div>
}
