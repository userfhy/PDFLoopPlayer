import type { CSSProperties } from 'vue'

export type FitMode = 'fit' | 'fill' | 'stretch' | 'width' | 'height'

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

export function computeImageStyle(
  naturalWidth: number,
  naturalHeight: number,
  rotation: number,
  viewportWidth: number,
  viewportHeight: number,
  safeHeight: number,
  fitMode: FitMode,
  padding = 32
): CSSProperties {
  const safeNatW = Math.max(1, naturalWidth)
  const safeNatH = Math.max(1, naturalHeight)
  const normalizedRot = ((rotation % 360) + 360) % 360
  const isQuarterTurn = normalizedRot === 90 || normalizedRot === 270
  const rotW = isQuarterTurn ? safeNatH : safeNatW
  const rotH = isQuarterTurn ? safeNatW : safeNatH

  if (fitMode === 'stretch') {
    return {
      width: `${Math.floor(isQuarterTurn ? viewportHeight : viewportWidth)}px`,
      height: `${Math.floor(isQuarterTurn ? viewportWidth : viewportHeight)}px`,
      transform: normalizedRot ? `rotate(${normalizedRot}deg)` : 'none',
      objectFit: 'fill'
    }
  }

  let scale: number
  switch (fitMode) {
    case 'fill':
      scale = Math.max(viewportWidth / rotW, viewportHeight / rotH)
      break
    case 'width':
      scale = viewportWidth / rotW
      break
    case 'height':
      scale = safeHeight / rotH
      break
    default:
      scale = Math.min(
        Math.max(1, viewportWidth - padding) / rotW,
        Math.max(1, safeHeight - padding) / rotH
      )
  }

  return {
    width: `${Math.max(1, Math.floor(safeNatW * scale))}px`,
    height: `${Math.max(1, Math.floor(safeNatH * scale))}px`,
    transform: normalizedRot ? `rotate(${normalizedRot}deg)` : 'none',
    objectFit: 'contain'
  }
}
