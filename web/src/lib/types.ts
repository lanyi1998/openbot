export type BotColor = 'teal' | 'violet' | 'blue' | 'amber' | 'rose' | 'slate' | 'green' | 'orange' | 'gray' | 'gold'

export type BotIcon = string

export interface Bot {
  id: string
  name: string
  description: string
  color: BotColor
  icon: BotIcon
  createdAt: number
  lastMessage?: Message
  pendingRun?: { id: string; status: string }
}

export interface Attachment {
  id: string
  name: string
  size: number
  contentType?: string
  localUrl?: string
}

export interface ReplySegment {
  content: string
  createdAt: number
}

export interface Message {
  id: string
  runId?: string
  role: 'user' | 'assistant' | 'event'
  content: string
  createdAt: number
  attachments?: Attachment[]
  pending?: boolean
}

export type BotForm = Pick<Bot, 'name' | 'description' | 'color' | 'icon'>

export interface BotFileEntry {
  name: string
  path: string
  directory: boolean
  size?: number
  modifiedAt?: string
}

export interface Routine {
  id: string
  botId: string
  name: string
  prompt: string
  cron?: string
  intervalMinutes: number
  enabled: boolean
  nextRunAt: string
  createdAt: string
}

export interface GroupRoutine {
  id: string
  groupId: string
  name: string
  prompt: string
  cron?: string
  intervalMinutes: number
  enabled: boolean
  nextRunAt: string
  createdAt: string
}

export interface BotLLMSettings {
  llmId: string
}

export interface BotLLMInput {
  llmId: string
}

export interface LLMInput {
  id?: string
  name: string
  apiFormat: string
  baseUrl: string
  model: string
  apiKey: string
}

export interface UserLLM {
  id: string
  name: string
  apiFormat: string
  baseUrl: string
  model: string
  hasKey: boolean
}

export interface UserProfile {
  name: string
  username: string
  email: string
  llms: UserLLM[]
}

export interface ShareLink {
  id: string
  token: string
  targetType: 'bot' | 'group'
  targetId: string
  targetName: string
  createdAt: number
}

export interface ShareMeta {
  targetType: 'bot' | 'group'
  targetName: string
  description?: string
  createdAt: string
  bot?: { name: string; description: string; color: BotColor; icon: BotIcon }
  group?: {
    name: string
    description: string
    members: { botId: string; name: string; description: string; color: BotColor; icon: BotIcon }[]
  }
  activeRun?: { id: string; status: string }
}

export interface ShareMessage {
  id: string
  runId?: string
  role?: string
  senderType?: string
  senderBotId?: string
  senderName?: string
  recipientBotId?: string
  recipientBotIds?: string[]
  visibility?: 'group' | 'private' | 'internal'
  content: string
  attachments?: Attachment[]
  createdAt: number
}

export interface ShareStreamEvent {
  delta?: string
  done?: boolean
  status?: string
  type?: string
  turnId?: string
  botId?: string
  botName?: string
  kind?: string
  messageId?: number
  error?: string
}

export interface RoutineForm {
  name: string
  prompt: string
  cron: string
  intervalMinutes: number
  enabled: boolean
}

export interface GroupMember {
  botId: string
  name: string
  description: string
  color: BotColor
  icon: BotIcon
  position: number
}

export interface GroupMessage {
  id: string
  groupId: string
  runId?: string
  turnId?: string
  senderType: 'user' | 'bot' | 'system'
  senderBotId?: string
  senderName?: string
  recipientBotId?: string
  recipientBotIds?: string[]
  visibility?: 'group' | 'private' | 'internal'
  content: string
  attachments?: Attachment[]
  createdAt: number
  pending?: boolean
}

export interface GroupRun {
  id: string
  groupId: string
  status: 'queued' | 'running' | 'completed' | 'failed' | 'cancelled'
  error?: string
}

export interface LiveGroupTurn {
  turnId: string
  botId: string
  botName: string
  kind?: string
  content: string
  done: boolean
  status?: string
  error?: string
  messageId?: number
}

export interface GroupStreamEvent {
  type: 'turn_start' | 'turn_delta' | 'turn_end' | 'run_end'
  turnId?: string
  botId?: string
  botName?: string
  kind?: string
  delta?: string
  content?: string
  messageId?: number
  status?: string
  error?: string
}

export interface GroupChat {
  id: string
  name: string
  description: string
  rules: string
  coordinatorBotId: string
  members: GroupMember[]
  lastMessage?: GroupMessage
  pendingRun?: { id: string; status: string }
  createdAt: number
  updatedAt: number
}

export interface GroupForm {
  name: string
  description: string
  rules: string
  coordinatorBotId: string
  botIds: string[]
}
