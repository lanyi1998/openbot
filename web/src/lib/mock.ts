import type { Bot, Message } from './types'

const now = Date.now()
const minutesAgo = (minutes: number) => now - minutes * 60_000

export const mockBots: Bot[] = [
  { id: 'project', name: '项目助手', description: '管理项目、跟踪进展和梳理每日任务', color: 'amber', icon: 'qq-animal-01', createdAt: minutesAgo(120) },
  { id: 'research', name: '信息研究员', description: '整理资料、研究趋势和撰写摘要', color: 'violet', icon: 'qq-animal-02', createdAt: minutesAgo(130) },
  { id: 'openbot', name: 'OpenBot', description: '你的通用 AI 助手', color: 'slate', icon: 'qq-animal-03', createdAt: minutesAgo(140) },
  { id: 'writer', name: '内容创作', description: '策划选题、撰写和润色内容', color: 'orange', icon: 'qq-boy-01', createdAt: minutesAgo(150) },
  { id: 'developer', name: '开发助手', description: '协助阅读代码、规划开发和解决技术问题', color: 'gray', icon: 'qq-boy-02', createdAt: minutesAgo(160) },
  { id: 'market', name: '市场观察', description: '发现市场动态和产品机会', color: 'orange', icon: 'qq-animal-05', createdAt: minutesAgo(170) },
  { id: 'data', name: '数据分析', description: '理解数据、拆解指标和整理报告', color: 'violet', icon: 'qq-girl-01', createdAt: minutesAgo(180) },
  { id: 'metrics', name: '指标监测', description: '跟踪重点指标和整理每日监测报告', color: 'rose', icon: 'qq-animal-06', createdAt: minutesAgo(190) },
  { id: 'schedule', name: '日程助理', description: '安排日程和提醒待办事项', color: 'green', icon: 'qq-girl-02', createdAt: minutesAgo(200) },
  { id: 'reading', name: '知识库', description: '整理读书笔记和知识卡片', color: 'gold', icon: 'qq-girl-01', createdAt: minutesAgo(210) },
  { id: 'planning', name: '方案规划', description: '拆解阶段目标与制定项目方案', color: 'amber', icon: 'qq-animal-03', createdAt: minutesAgo(220) },
]

const message = (id: string, role: Message['role'], content: string, minutes: number): Message => ({
  id, role, content, createdAt: minutesAgo(minutes),
})

export const mockMessages: Record<string, Message[]> = {
  project: [
    message('project-1', 'assistant', '今日项目进展已经整理好了，所有事项都更新到了项目管理文档中。\n\n- 产品需求文档：本轮修改已完成，主要交互流程已经补充说明，等待团队确认。\n- 开发任务：完成 8 项，剩余 3 项，明天会安排优先处理。\n- 设计方案：新版页面已提交审核，移动端布局和细节还需要进一步确认。\n- 测试清单：本周的测试结果已经记录，状态为 `待复查`，发布前还会进行一次完整验证。\n- 项目文档：已经同步了最新的任务状态和阶段目标，反馈事项也都记录在里面。\n\n之前没有完成的事项今天都复查过了，有新的进展会及时同步到每日汇报中。', 44),
    message('project-2', 'user', '我觉得每天的进展汇报还是有点长，尽量精简一下吧。每天重点看还没完成的任务和需要我确认的事项就好。', 7),
    message('project-3', 'assistant', '我先看看每天的汇报主要包含哪些内容，再把已经完成的任务归纳到一起，目标是每天只关注需要继续处理的事项。', 6),
    message('project-4', 'event', '已更新例行任务 · 每日项目进度', 5),
    message('project-5', 'assistant', '已经改好了。从明天早上 10:00 那轮开始，「每日项目进度」会先汇总各项工作，在当天全部完成后更新一次项目文档，并汇报一次。已经完成的事项只合并成一段简短的摘要。\n\n现在还需要确认几个重点。最近 7 天的项目记录里，需求文档已经更新了 3 次，新版页面还剩 2 项移动端适配任务。按阶段看，设计和开发的主要工作已经完成，本周会重点检查发布前的测试清单。需要你确认的是本周优先完成当前版本，还是同步推进下一阶段的方案。各项待办的负责人和预期完成时间也已记录，我会把相关信息整理出来方便你查看。\n\n改完后每天仍会在 10:00、15:00、20:00 各检查一次任务进度，但每次只记录有变化的事项。如果还在处理，或者当天已经汇报过，就继续等待更新。遇到影响交付时间的事项，我会单独提醒你。今天的项目进度之前已经整理完成，明天开始按新的格式汇报。', 4),
  ],
  research: [message('research-1', 'assistant', '今天的资料已经整理好，可以继续从产品趋势和用户反馈两个方向深入研究。', 28)],
  openbot: [message('openbot-1', 'assistant', '你好，我是你的 AI 助手。有什么想聊的，或者需要我一起完成的任务？', 50)],
  writer: [message('writer-1', 'assistant', '我整理了 5 个新的内容选题，可以从你最感兴趣的一个开始。', 76)],
  developer: [message('developer-1', 'assistant', '开发任务已经梳理完成，接下来可以从组件拆分开始。', 92)],
  market: [message('market-1', 'assistant', '本周的产品动态已汇总，发现了几个值得关注的新方向。', 130)],
  data: [message('data-1', 'assistant', '指标报告已整理，主要变化集中在活跃用户和留存率。', 150)],
  metrics: [message('metrics-1', 'assistant', '同一时间段的指标对比可以这样看，主要变化已经整理到报告中。', 180)],
  schedule: [message('schedule-1', 'assistant', '明日有 2 个待办事项，上午的时间还可以自由安排。', 200)],
  reading: [message('reading-1', 'assistant', '新的阅读笔记已归档，我也整理了其中的关键概念。', 220)],
  planning: [message('planning-1', 'assistant', '已经整理好了。下一阶段的方案可以根据现有目标继续推进。', 240)],
}

function buildReply(bot: Bot, content: string, fileCount: number) {
  const topic = content.trim().replace(/\s+/g, ' ').slice(0, 80)
  const acknowledgement = fileCount ? `我已收到 ${fileCount} 个附件。` : '明白了。'
  const focus = bot.id === 'project'
    ? '梳理待办事项，明确优先级和下一步安排。'
    : bot.id === 'research'
      ? '整理已有信息，明确需要进一步核实的内容。'
      : '拆解目标，整理可执行的下一步。'

  return `${acknowledgement}${topic ? ` 关于「${topic}」，我会先${focus}` : ` 我会先${focus}`}\n\n**接下来的计划**\n\n- 明确当前的目标与关键要求。\n- 整理已有信息，列出需要补充的内容。\n- 汇总下一步的处理建议，方便你确认。\n\n目前这是一次模拟回复，后续接入真实的 AI 服务后，我就可以根据上下文继续处理你的任务。`
}

function wait(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException('Aborted', 'AbortError'))
      return
    }

    const abort = () => {
      clearTimeout(timer)
      reject(new DOMException('Aborted', 'AbortError'))
    }
    const timer = window.setTimeout(() => {
      signal.removeEventListener('abort', abort)
      resolve()
    }, ms)
    signal.addEventListener('abort', abort, { once: true })
  })
}

export async function* streamMockReply(bot: Bot, content: string, fileCount: number, signal: AbortSignal) {
  const reply = buildReply(bot, content, fileCount)
  await wait(450, signal)

  for (let i = 0; i < reply.length; i += 5) {
    yield reply.slice(i, i + 5)
    await wait(36, signal)
  }
}
