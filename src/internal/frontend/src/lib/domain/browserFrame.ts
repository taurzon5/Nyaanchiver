/**
 * Where the Browser page frames KasmVNC's web client (decisions/187): the app serves it under
 * /browser/vnc/, and the client builds its WebSocket address from its `path` setting, which
 * defaults to the root. `resize=remote` makes the display follow the frame's size.
 */
export const BROWSER_PROXY_PREFIX = '/browser/vnc/'

export function browserFrameURL(): string {
  const params = new URLSearchParams({
    path: BROWSER_PROXY_PREFIX.replace(/^\//, '') + 'websockify',
    autoconnect: '1',
    resize: 'remote',
    reconnect: '1',
  })
  return `${BROWSER_PROXY_PREFIX}index.html?${params.toString()}`
}

/** A part named in BrowserStatus.missing that the browser can't start without. */
export function isRequiredPart(part: string): boolean {
  return part !== 'window_manager'
}
