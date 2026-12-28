export function splitRoutineContent(content: string) {
  const header = /^\[Routine: (.*?)\]\n/s.exec(content)
  return { name: header?.[1], prompt: content.slice(header?.[0].length ?? 0) }
}
