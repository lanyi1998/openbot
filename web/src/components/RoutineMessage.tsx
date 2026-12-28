import { Clock3 } from 'lucide-react'
import { t } from '../lib/i18n'
import { splitRoutineContent } from '../lib/routineMessage'

export default function RoutineMessage({ content }: { content: string }) {
  const { name, prompt } = splitRoutineContent(content)
  return <details className="conversation-event mx-auto w-fit max-w-full">
    <summary className="cursor-pointer text-center">
      <Clock3 className="inline-block mx-1 align-middle" size={14} />
      {t('定时任务')}{name && <strong className="ml-2 text-base-content">{name}</strong>}
    </summary>
    <div className="mt-2 rounded-xl bg-base-200 p-3 whitespace-pre-wrap text-sm text-base-content">{prompt}</div>
  </details>
}
