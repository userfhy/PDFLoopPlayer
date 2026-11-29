export interface PDFItem {
  id: string
  path: string
  name: string
  enabled: boolean
  pageDuration: number
  totalDuration: number
  timingMode: 'page' | 'document'
  sortOrder: number
  fileSize: number
  modifiedAt: string
}
