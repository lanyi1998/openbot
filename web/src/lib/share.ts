export function shareURL(token: string) {
  const { origin, pathname } = window.location
  return `${origin}${pathname}?share=${encodeURIComponent(token)}`
}
