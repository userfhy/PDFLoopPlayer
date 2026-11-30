import type { CSSProperties } from 'vue'

export type FitMode = 'fit' | 'fill' | 'stretch' | 'width' | 'height'

export const fitModeOptions = [
  { value: 'fit', label: 'fit' },
  { value: 'fill', label: 'fill' },
  { value: 'stretch', label: 'stretch' },
  { value: 'width', label: 'fitWidth' },
  { value: 'height', label: 'fitHeight' }
] as const

export function isFitMode(value: unknown): value is FitMode {
  return fitModeOptions.some(option => option.value === value)
}

export function resolveFitMode(fileMode: unknown, globalMode: FitMode): FitMode {
  return isFitMode(fileMode) ? fileMode : globalMode
}

export interface PlaybackCommand {
  action: string
  value: string
}

const IMAGE_MIME_MAP: Record<string, string> = {
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.webp': 'image/webp',
  '.bmp': 'image/bmp',
  '.gif': 'image/gif',
  '.svg': 'image/svg+xml',
  '.avif': 'image/avif'
}

export function getExtensionBadge(name: string, mediaType: string): string {
  if (mediaType === 'text') return 'TXT'
  if (mediaType !== 'image') return 'PDF'
  const dot = name.lastIndexOf('.')
  if (dot < 0) return 'IMG'
  const ext = name.slice(dot + 1).toUpperCase()
  if (ext === 'JPEG') return 'JPG'
  return ext.slice(0, 4) || 'IMG'
}

export function mimeTypeForFilename(name: string): string {
  const dot = name.lastIndexOf('.')
  if (dot < 0) return 'application/octet-stream'
  const ext = name.slice(dot).toLowerCase()
  return IMAGE_MIME_MAP[ext] ?? 'image/*'
}

export function base64ToBytes(base64: string): Uint8Array {
  const binary = atob(base64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes
}

export function base64ToObjectUrl(base64: string, mimeType: string): string {
  const bytes = base64ToBytes(base64)
  const copy = new Uint8Array(bytes.byteLength)
  copy.set(bytes)
  return URL.createObjectURL(new Blob([copy], { type: mimeType }))
}

export function computeMediaLayout(
  width: number,
  height: number,
  fitMode: FitMode,
  viewportWidth: number,
  viewportHeight: number,
  safeHeight = viewportHeight,
  padding = 0
) {
  const widthScale = Math.max(1, viewportWidth) / width
  const heightScale = Math.max(1, viewportHeight) / height
  if (fitMode === 'stretch') {
    return { scale: Math.min(Math.max(widthScale, heightScale), 3), width: viewportWidth, height: viewportHeight }
  }
  let scale: number
  switch (fitMode) {
    case 'fill':
      scale = Math.max(widthScale, heightScale)
      break
    case 'width':
      scale = widthScale
      break
    case 'height':
      scale = Math.max(1, safeHeight) / height
      break
    default:
      scale = Math.min(Math.max(1, viewportWidth - padding) / width, Math.max(1, safeHeight - padding) / height)
  }
  return { scale, width: width * scale, height: height * scale }
}

export function computeImageStyle(
  naturalWidth: number,
  naturalHeight: number,
  rotation: number,
  viewportWidth: number,
  viewportHeight: number,
  safeHeight: number,
  fitMode: FitMode,
  padding: number
): CSSProperties {
  const safeNatW = Math.max(1, naturalWidth)
  const safeNatH = Math.max(1, naturalHeight)
  const normalizedRot = ((rotation % 360) + 360) % 360
  const isQuarterTurn = normalizedRot === 90 || normalizedRot === 270
  const size = computeMediaLayout(
    isQuarterTurn ? safeNatH : safeNatW,
    isQuarterTurn ? safeNatW : safeNatH,
    fitMode,
    viewportWidth,
    viewportHeight,
    safeHeight,
    padding
  )
  return {
    width: `${Math.max(1, Math.floor(isQuarterTurn ? size.height : size.width))}px`,
    height: `${Math.max(1, Math.floor(isQuarterTurn ? size.width : size.height))}px`,
    transform: normalizedRot ? `rotate(${normalizedRot}deg)` : 'none',
    objectFit: fitMode === 'stretch' ? 'fill' : 'contain'
  }
}
