import * as pdfjsLib from 'pdfjs-dist'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { t } from './i18n'
import { computeMediaLayout, type FitMode } from './media'
import { decodeText, paginateText, textPageLayout } from './textDocument'
import { withPlaybackTimeout } from './playbackTimeout'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc

export type PagedDocument = { numPages: number } & (
  { kind: 'pdf'; pdf: pdfjsLib.PDFDocumentProxy } |
  { kind: 'text'; pages: string[][] }
)

export interface PagedDocumentTask {
  promise: Promise<PagedDocument>
  destroy(): Promise<void>
}

export function loadPagedDocument(bytes: Uint8Array, mediaType: string): PagedDocumentTask {
  if (mediaType !== 'text') {
    const task = pdfjsLib.getDocument({ data: bytes })
    return {
      promise: task.promise.then(pdf => ({ kind: 'pdf', numPages: pdf.numPages, pdf })),
      destroy: () => task.destroy()
    }
  }
  let cancelled = false
  return {
    promise: Promise.resolve().then(() => {
      if (cancelled) throw new Error(t('pageRenderFailed'))
      let text: string
      try {
        text = decodeText(bytes)
      } catch {
        throw new Error(t('invalidTextEncoding'))
      }
      if (!text) throw new Error(t('emptyFile'))
      const context = document.createElement('canvas').getContext('2d')
      if (!context) throw new Error(t('pageRenderFailed'))
      context.font = textPageLayout.font
      context.fontKerning = 'none'
      const { width, height, margin, lineHeight } = textPageLayout
      const pages = paginateText(text, glyph => context.measureText(glyph).width, width - 2 * margin, Math.floor((height - 2 * margin) / lineHeight))
      return { kind: 'text', numPages: pages.length, pages }
    }),
    destroy: async () => { cancelled = true }
  }
}

interface PageFrame {
  buffer: HTMLCanvasElement
  width: number
  height: number
}

export async function renderPagedPage(
  source: PagedDocument,
  pageNumber: number,
  rotation: number,
  fitMode: FitMode,
  viewportWidth: number,
  viewportHeight: number,
  { projection = false, padding = 32 }: { projection?: boolean; padding?: number } = {}
): Promise<PageFrame> {
  const pdf = source.kind === 'pdf' ? source.pdf : null
  const page = pdf
    ? await withPlaybackTimeout(pdf.getPage(pageNumber), 30000, () => t('playbackRenderTimeout'))
    : null
  const angle = ((rotation + (page?.rotate ?? 0)) % 360 + 360) % 360
  const quarterTurn = angle === 90 || angle === 270
  const text = textPageLayout
  const base = page?.getViewport({ scale: 1, rotation: angle }) ?? {
    width: quarterTurn ? text.height : text.width,
    height: quarterTurn ? text.width : text.height
  }
  const layout = computeMediaLayout(base.width, base.height, fitMode, viewportWidth, viewportHeight, viewportHeight, padding)
  const viewport = page?.getViewport({ scale: layout.scale, rotation: angle })
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  const buffer = document.createElement('canvas')
  buffer.width = Math.max(1, Math.floor((viewport?.width ?? base.width * layout.scale) * dpr))
  buffer.height = Math.max(1, Math.floor((viewport?.height ?? base.height * layout.scale) * dpr))
  const context = buffer.getContext('2d')
  if (!context) throw new Error(t('pageRenderFailed'))

  if (page && viewport) {
    const task = page.render({
      canvas: buffer,
      canvasContext: context,
      viewport,
      // PDF.js uses requestAnimationFrame for display intent. Offscreen projection
      // must still finish if the WebView stops receiving animation frames.
      intent: projection ? 'print' : 'display',
      transform: dpr === 1 ? undefined : [dpr, 0, 0, dpr, 0, 0]
    })
    await withPlaybackTimeout(task.promise, 30000, () => t('playbackRenderTimeout'), () => task.cancel())
  } else if (source.kind === 'text') {
    const lines = source.pages[pageNumber - 1]
    if (!lines) throw new Error(t('pageRenderFailed'))
    context.fillStyle = '#fff'
    context.fillRect(0, 0, buffer.width, buffer.height)
    context.translate(buffer.width / 2, buffer.height / 2)
    context.scale(buffer.width / base.width, buffer.height / base.height)
    context.rotate(angle * Math.PI / 180)
    context.translate(-text.width / 2, -text.height / 2)
    context.font = text.font
    context.fontKerning = 'none'
    context.textBaseline = 'top'
    context.fillStyle = '#1b1b1b'
    lines.forEach((line, i) => context.fillText(line, text.margin, text.margin + i * text.lineHeight, text.width - 2 * text.margin))
  }
  return { buffer, width: layout.width, height: layout.height }
}

export function showPageFrame(canvas: HTMLCanvasElement, frame: PageFrame): boolean {
  const context = canvas.getContext('2d')
  if (!context) return false
  canvas.width = frame.buffer.width
  canvas.height = frame.buffer.height
  canvas.style.width = `${Math.max(1, Math.floor(frame.width))}px`
  canvas.style.height = `${Math.max(1, Math.floor(frame.height))}px`
  context.drawImage(frame.buffer, 0, 0)
  return true
}
