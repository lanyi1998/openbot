import type { GroupStreamEvent, LiveGroupTurn, ShareStreamEvent } from './types'

export function updateGroupTurns(turns: LiveGroupTurn[], event: GroupStreamEvent | ShareStreamEvent): LiveGroupTurn[] {
  const { turnId, type } = event
  if (!turnId) return turns
  if (type === 'turn_start') {
    if (turns.some((turn) => turn.turnId === turnId)) return turns
    return [...turns, {
      turnId, botId: event.botId ?? '', botName: event.botName ?? 'Bot', kind: event.kind,
      segment: 0, createdAt: Infinity, content: '', done: false,
    }]
  }
  const index = turns.findIndex((turn) => turn.turnId === turnId && !turn.done)
  if (index < 0) return turns
  if (type === 'turn_end') {
    return turns.map((turn, i) => turn.turnId === turnId
      ? { ...turn, done: true, messageId: event.messageId, status: i === index ? event.status : undefined, error: event.error }
      : turn)
  }
  if (type !== 'turn_delta' || !event.delta) return turns
  const current = turns[index]
  const segment = event.segment ?? 0
  if (segment < current.segment) return turns
  const next = [...turns]
  const createdAt = event.createdAt ?? Date.now()
  if (current.segment !== segment && current.content) {
    next[index] = { ...current, done: true }
    next.push({ ...current, segment, createdAt, content: event.delta })
  } else {
    next[index] = { ...current, segment, createdAt: current.content ? current.createdAt : createdAt, content: current.content + event.delta }
  }
  return next
}

// A turn may persist several messages. Replace all its streamed parts together.
export function groupTimeline<T extends { id: string; turnId?: string; createdAt: number }>(messages: T[], turns: LiveGroupTurn[]) {
  const savedIds = new Set(messages.map((message) => message.id))
  const savedTurns = new Set(messages.map((message) => message.turnId).filter(Boolean))
  const live = turns.filter((turn) => !savedTurns.has(turn.turnId) && (!turn.messageId || !savedIds.has(String(turn.messageId))))
  return [...messages, ...live].sort((a, b) => a.createdAt - b.createdAt)
}
