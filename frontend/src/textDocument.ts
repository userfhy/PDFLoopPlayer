export const textPageLayout = {
  width: 794,
  height: 1123,
  margin: 56,
  lineHeight: 32,
  font: '22px Consolas, "Microsoft YaHei", "Segoe UI Emoji", monospace'
} as const

export function decodeText(bytes: Uint8Array): string {
  const decode = (label: string) => new TextDecoder(label, { fatal: true }).decode(bytes)
  let text: string
  if (bytes[0] === 0xff && bytes[1] === 0xfe) {
    text = decode('utf-16le')
  } else if (bytes[0] === 0xfe && bytes[1] === 0xff) {
    text = decode('utf-16be')
  } else if (bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf) {
    text = decode('utf-8')
  } else {
    try {
      text = decode('utf-8')
    } catch {
      text = decode('gb18030')
    }
  }
  // Avoid treating binary inputs or unsupported BOM-less UTF-16 as plain text.
  for (let code = 0; code < 32; code++) {
    if (code !== 9 && code !== 10 && code !== 13 && text.includes(String.fromCharCode(code))) {
      throw new Error('Unexpected control character in plain text')
    }
  }
  return text
}

// Paginate using fixed logical dimensions. Only the final canvas is resized or rotated.
export function paginateText(text: string, measure: (grapheme: string) => number, lineWidth: number, linesPerPage: number): string[][] {
  const pages: string[][] = [[]]
  let page = pages[0]
  const pushLine = (line: string) => {
    if (page.length === linesPerPage) {
      page = []
      pages.push(page)
    }
    page.push(line)
  }
  const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
  const widths = new Map<string, number>()
  const normalized = text.replace(/\r\n?/g, '\n').replace(/\n$/, '')
  for (const line of normalized.split('\n')) {
    let row = ''
    let rowWidth = 0
    for (const { segment } of segmenter.segment(line)) {
      const glyph = segment === '\t' ? '    ' : segment
      let width = widths.get(glyph)
      if (width === undefined) {
        width = measure(glyph)
        if (widths.size < 4096) widths.set(glyph, width)
      }
      if (row && rowWidth + width > lineWidth) {
        pushLine(row)
        row = ''
        rowWidth = 0
      }
      row += glyph
      rowWidth += width
    }
    pushLine(row)
  }
  return pages
}
