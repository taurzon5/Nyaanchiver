import type { BrowserQuality } from '../api/client.js'

/**
 * Where the Browser page frames KasmVNC's web client (decisions/187): the app serves it under
 * /browser/vnc/, and the client builds its WebSocket address from its `path` setting, which
 * defaults to the root. `resize=remote` makes the display follow the frame's size.
 */
export const BROWSER_PROXY_PREFIX = '/browser/vnc/'

/**
 * KasmVNC's video-quality presets. Its own default, medium (2), drops to 960x540 and quality 4
 * while the page moves, which reads as blurry; the app asks for high (3) unless browser_quality
 * says otherwise (the user's choice, 2026-11-28).
 */
const VIDEO_QUALITY: Record<BrowserQuality, number> = { medium: 2, high: 3, extreme: 4, lossless: 5 }

/**
 * The frame's address. `pixelRatio` is the viewing screen's devicePixelRatio: above 1 (a scaled or
 * HiDPI screen) the client renders at the screen's real pixels instead of being stretched.
 * KasmVNC's client keeps a setting the user changed in its own panel (localStorage) over these.
 */
export function browserFrameURL(quality: BrowserQuality | undefined = 'high', pixelRatio = 1): string {
  const params = new URLSearchParams({
    path: BROWSER_PROXY_PREFIX.replace(/^\//, '') + 'websockify',
    autoconnect: '1',
    resize: 'remote',
    reconnect: '1',
    video_quality: String(VIDEO_QUALITY[quality] ?? VIDEO_QUALITY.high),
  })
  if (pixelRatio > 1) params.set('enable_hidpi', '1')
  return `${BROWSER_PROXY_PREFIX}index.html?${params.toString()}`
}

/** A part named in BrowserStatus.missing that the browser can't start without. */
export function isRequiredPart(part: string): boolean {
  return part !== 'window_manager'
}

/** The viewer's pixel ratio as the app keeps it: 1 to 4, two decimals (browser.NormalizeScale). */
export function viewerScale(pixelRatio: number): number {
  if (!(pixelRatio > 1)) return 1
  return Math.round(Math.min(pixelRatio, 4) * 100) / 100
}

/**
 * Whether KasmVNC's display canvas (its pixel size) no longer matches the frame (its CSS size times
 * the pixel ratio). Measured on 2026-11-28: a few seconds after a fresh start the client's display
 * can shrink (735x426 in an 882x678 frame at 2x, stretched and blurry) until a resize event makes it
 * ask again. A pixel or two of rounding doesn't count (decisions/187).
 */
export function frameNeedsResize(
  canvas: { width: number; height: number },
  frame: { width: number; height: number },
  pixelRatio: number,
): boolean {
  if (canvas.width === 0 || frame.width === 0) return false
  const scale = pixelRatio > 1 ? pixelRatio : 1
  return Math.abs(canvas.width - frame.width * scale) > 2 || Math.abs(canvas.height - frame.height * scale) > 2
}
