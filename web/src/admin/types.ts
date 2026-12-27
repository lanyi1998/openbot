export interface AdminSession {
  remember: boolean
  token: string
  username: string
  mustChangePassword?: boolean
}

export interface AdminBotRow {
  botId: string
  name: string
  deleting: boolean
  deleted?: boolean
  deletedCount?: number
  queued: number
  running: number
  totalRuns: number
  inputTokens: number
  outputTokens: number
}

export interface AdminUserRow {
  id: number
  username: string
  email: string
  nickname: string
  isDelete: boolean
  createdAt: string
  bots: AdminBotRow[]
  botCount: number
  queued: number
  running: number
  totalRuns: number
  inputTokens: number
  outputTokens: number
}

export interface AdminUsersPage {
  users: AdminUserRow[]
  total: number
  page: number
  pages: number
}

export interface AdminOverview {
  totalUsers: number
  runningBots: number
}

export interface AdminLLMModel {
  id: number
  name: string
  apiFormat: string
  baseUrl: string
  model: string
  hasKey: boolean
  enableTools: boolean
  enableVision: boolean
  contextChars: number
  enabled: boolean
  isDefault: boolean
  createdAt: string
  updatedAt: string
}

export interface AdminLLMInput {
  name: string
  apiFormat: string
  baseUrl: string
  model: string
  apiKey: string
  contextChars: number
  enableTools: boolean
  enableVision: boolean
  enabled: boolean
  isDefault: boolean
}

export interface AdminMCPServer {
  id: string
  name: string
  endpoint: string
  allowedTools: string
  hasToken: boolean
  enabled: boolean
  successCount: number
  failureCount: number
  createdAt: string
}

export interface AdminMCPTool {
  name: string
  description: string
}

export interface AdminMCPInput {
  id?: string
  name: string
  endpoint: string
  token: string
  allowedTools: string
  enabled: boolean
}

export interface AdminRuntimeCheck {
  name: string
  ready: boolean
  pending: boolean
  detail: string
}

export interface AdminRuntimeRun {
  id: string
  userId: number
  botId: string
  botName: string
  status: string
  error: string
  failureStage: string
  failureDetail: string
  claimed: boolean
  createdAt: string
  startedAt?: string
  finishedAt?: string
  duration: string
}

export interface AdminRuntimePage {
  checks: AdminRuntimeCheck[]
  runs: AdminRuntimeRun[]
  total: number
  page: number
  pages: number
}

export interface AdminSkill {
  name: string
  description: string
  updatedAt: string
  enabled: boolean
}
