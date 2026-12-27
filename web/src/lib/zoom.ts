// iOS Safari 会忽略 viewport 的 user-scalable=no，直接拦截双指缩放手势。
export function lockZoom() {
  for (const name of ['gesturestart', 'gesturechange']) {
    document.addEventListener(name, (event) => event.preventDefault())
  }
}
