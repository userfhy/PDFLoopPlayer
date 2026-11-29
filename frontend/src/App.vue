<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import { Browser, Events } from '@wailsio/runtime'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import type { PDFItem, PlaybackState } from '../bindings/github.com/userfhy/PDFLoopPlayer/models'
import {
  DeletePDF,
  GetPDFData,
  GetPlaybackSettings,
  GetPlaybackState,
  ListPDFs,
  ListScreens,
  MovePDF,
  OpenPlaybackWindow,
  PickFolder,
  PickPDFs,
  ScanFolder,
  SendPlaybackCommand,
  UpdatePDFSettings,
  UpdatePlaybackSettings
} from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'
import {
  base64ToBytes,
  base64ToObjectUrl,
  computeImageStyle,
  getExtensionBadge,
  mimeTypeForFilename,
  type FitMode
} from './media'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc
const appVersion = __APP_VERSION__

const items = ref<PDFItem[]>([])
const loading = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const saveHint = ref('')
const isSaving = ref(false)
const folderPath = ref('')
const previewItem = ref<PDFItem | null>(null)
const previewPage = ref(1)
const previewTotalPages = ref(0)
const previewCanvas = ref<HTMLCanvasElement | null>(null)
const previewLoading = ref(false)
const previewRotation = ref(0)
const previewPDF = shallowRef<pdfjsLib.PDFDocumentProxy | null>(null)
const previewImageUrl = ref('')
const previewImageNatural = ref<{ width: number; height: number } | null>(null)
let previewLoadingTask: pdfjsLib.PDFDocumentLoadingTask | null = null
const pendingDeleteItem = ref<PDFItem | null>(null)
const filterText = ref('')
const screens = ref<{ id: string; name: string; isPrimary: boolean }[]>([])
const selectedScreenId = ref('')
type PlayMode = 'sequential' | 'random'
type RepeatMode = 'loop' | 'once'
const playMode = ref<PlayMode>('sequential')
const repeatMode = ref<RepeatMode>('loop')
let playbackSettingsSavePromise: Promise<void> | null = null
const remoteState = ref<PlaybackState>({
  active: false,
  remote: false,
  screenName: '',
  itemName: '',
  itemIndex: 0,
  totalItems: 0,
  pageNumber: 0,
  totalPages: 0,
  mediaType: 'pdf',
  playMode: 'sequential',
  repeatMode: 'loop',
  fitMode: 'fit',
  paused: false,
  secondsLeft: 0,
  progress: 0,
  rotation: 0,
  errorMessage: ''
})
const remoteFitMode = ref<FitMode>('fit')
let unsubscribePlaybackState: (() => void) | null = null
let unsubscribeFileDrop: (() => void) | null = null

const previewImageStyle = computed(() => {
  if (!previewImageNatural.value) return undefined
  const maxWidth = Math.max(320, Math.min(window.innerWidth - 160, 1080))
  const maxHeight = Math.max(300, window.innerHeight - 210)
  return computeImageStyle(
    previewImageNatural.value.width,
    previewImageNatural.value.height,
    previewRotation.value,
    maxWidth,
    maxHeight,
    maxHeight,
    'fit',
    0
  )
})

let toastTimer: ReturnType<typeof setTimeout> | undefined
let saveHintTimer: ReturnType<typeof setTimeout> | undefined
const saveTimers = new Map<string, ReturnType<typeof setTimeout>>()
const inFlightSaves = new Map<string, Promise<void>>()

type Theme = 'dark' | 'light'
const theme = ref<Theme>(localStorage.getItem('pdf-loop-player-theme') === 'dark' ? 'dark' : 'light')
document.documentElement.dataset.theme = theme.value

function openExternalLink(url: string) {
  void Browser.OpenURL(url).catch(showError)
}

function toggleTheme() {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
  document.documentElement.dataset.theme = theme.value
  localStorage.setItem('pdf-loop-player-theme', theme.value)
}

const enabledCount = computed(() => items.value.filter(item => item.enabled).length)
const totalSize = computed(() => items.value.reduce((sum, item) => sum + item.fileSize, 0))
const isFiltered = computed(() => filterText.value.trim().length > 0)
const filteredItems = computed(() => {
  const keyword = filterText.value.trim().toLowerCase()
  if (!keyword) return items.value
  return items.value.filter(item =>
    item.name.toLowerCase().includes(keyword) ||
    item.path.toLowerCase().includes(keyword)
  )
})

function clearNotice() {
  errorMessage.value = ''
  successMessage.value = ''
  if (toastTimer) {
    clearTimeout(toastTimer)
    toastTimer = undefined
  }
}

function showSuccess(message: string) {
  errorMessage.value = ''
  successMessage.value = message
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    successMessage.value = ''
  }, 2800)
}

function showError(error: unknown) {
  successMessage.value = ''
  errorMessage.value = error instanceof Error ? error.message : String(error)
  if (toastTimer) {
    clearTimeout(toastTimer)
    toastTimer = undefined
  }
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

function clampInt(value: number, min: number, max: number, fallback: number) {
  if (!Number.isFinite(value)) return fallback
  return Math.min(max, Math.max(min, Math.round(value)))
}

async function loadItems(silent = false) {
  loading.value = true
  if (!silent) clearNotice()
  try {
    items.value = (await ListPDFs()) ?? []
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function addPDFs() {
  loading.value = true
  clearNotice()
  try {
    const prevCount = items.value.length
    items.value = (await PickPDFs()) ?? []
    if (items.value.length > prevCount) {
      showSuccess(`已添加 ${items.value.length - prevCount} 个文件到播放列表`)
    }
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function addFolder() {
  loading.value = true
  clearNotice()
  try {
    const prevCount = items.value.length
    items.value = (await PickFolder()) ?? []
    if (items.value.length > prevCount) {
      showSuccess(`目录扫描完成，新增 ${items.value.length - prevCount} 个文件`)
    } else {
      showSuccess('目录扫描完成')
    }
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function scanTypedFolder() {
  if (!folderPath.value.trim()) {
    showError('请先输入文件夹路径')
    return
  }
  loading.value = true
  clearNotice()
  try {
    const prevCount = items.value.length
    items.value = (await ScanFolder(folderPath.value.trim())) ?? []
    const added = Math.max(0, items.value.length - prevCount)
    showSuccess(added > 0 ? `扫描完成，新增 ${added} 个文件` : '文件夹扫描完成')
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function saveSettings(item: PDFItem) {
  const existingTimer = saveTimers.get(item.id)
  if (existingTimer) {
    clearTimeout(existingTimer)
    saveTimers.delete(item.id)
  }

  item.pageDuration = clampInt(Number(item.pageDuration), 1, 3600, 10)
  item.totalDuration = clampInt(Number(item.totalDuration), 1, 86400, 60)
  item.rotation = [0, 90, 180, 270].includes(Number(item.rotation)) ? Number(item.rotation) : 0

  isSaving.value = true
  saveHint.value = '正在保存…'
  const task = (async () => {
    try {
      await UpdatePDFSettings(
        item.id,
        item.enabled,
        item.pageDuration,
        item.totalDuration,
        item.timingMode,
        item.rotation
      )
      saveHint.value = '已自动保存'
      if (saveHintTimer) clearTimeout(saveHintTimer)
      saveHintTimer = setTimeout(() => {
        saveHint.value = ''
      }, 2200)
    } catch (error) {
      saveHint.value = ''
      showError(error)
      await loadItems(true)
    } finally {
      inFlightSaves.delete(item.id)
      isSaving.value = inFlightSaves.size > 0
    }
  })()
  inFlightSaves.set(item.id, task)
  await task
}

function scheduleSave(item: PDFItem) {
  const existingTimer = saveTimers.get(item.id)
  if (existingTimer) clearTimeout(existingTimer)
  const rawValue = item.timingMode === 'page' ? item.pageDuration : item.totalDuration
  if (String(rawValue ?? '').trim() === '') {
    saveHint.value = '待保存…'
    return
  }
  saveHint.value = '待保存…'
  saveTimers.set(
    item.id,
    setTimeout(() => {
      saveTimers.delete(item.id)
      void saveSettings(item)
    }, 450)
  )
}

async function flushPendingSaves() {
  const pendingIds = Array.from(saveTimers.keys())
  for (const id of pendingIds) {
    const timer = saveTimers.get(id)
    if (timer) clearTimeout(timer)
    saveTimers.delete(id)
    const item = items.value.find(entry => entry.id === id)
    if (item) await saveSettings(item)
  }
  if (inFlightSaves.size > 0) {
    await Promise.all(Array.from(inFlightSaves.values()))
  }
  if (playbackSettingsSavePromise) {
    await playbackSettingsSavePromise
  }
}

async function loadPlaybackSettings() {
  try {
    const settings = await GetPlaybackSettings()
    if (settings) {
      playMode.value = settings.playMode === 'random' ? 'random' : 'sequential'
      repeatMode.value = settings.repeatMode === 'once' ? 'once' : 'loop'
    }
  } catch (error) {
    showError(error)
  }
}

async function savePlaybackSettings(nextPlayMode: PlayMode, nextRepeatMode: RepeatMode) {
  const prevPlayMode = playMode.value
  const prevRepeatMode = repeatMode.value
  playMode.value = nextPlayMode
  repeatMode.value = nextRepeatMode
  isSaving.value = true
  saveHint.value = '正在保存…'

  const task = (async () => {
    try {
      await UpdatePlaybackSettings(nextPlayMode, nextRepeatMode)
      saveHint.value = '已自动保存'
      if (saveHintTimer) clearTimeout(saveHintTimer)
      saveHintTimer = setTimeout(() => {
        saveHint.value = ''
      }, 2200)
    } catch (error) {
      playMode.value = prevPlayMode
      repeatMode.value = prevRepeatMode
      saveHint.value = ''
      showError(error)
    } finally {
      playbackSettingsSavePromise = null
      isSaving.value = inFlightSaves.size > 0
    }
  })()
  playbackSettingsSavePromise = task
  await task
}

function askRemoveItem(item: PDFItem) {
  pendingDeleteItem.value = item
}

async function confirmRemoveItem() {
  const item = pendingDeleteItem.value
  if (!item) return
  pendingDeleteItem.value = null
  try {
    await DeletePDF(item.id)
    items.value = (await ListPDFs()) ?? []
    showSuccess(`已从列表移除「${item.name}」（原始文件未删除）`)
  } catch (error) {
    showError(error)
  }
}

async function moveItem(item: PDFItem, direction: number) {
  try {
    await MovePDF(item.id, direction)
    items.value = (await ListPDFs()) ?? []
  } catch (error) {
    showError(error)
  }
}
const draggedItemID = ref<string | null>(null)

function startItemDrag(event: DragEvent, item: PDFItem) {
  if (isFiltered.value) {
    event.preventDefault()
    return
  }
  draggedItemID.value = item.id
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', item.id)
    const row = (event.currentTarget as HTMLElement).closest('tr')
    if (row) {
      const bounds = row.getBoundingClientRect()
      event.dataTransfer.setDragImage(row, event.clientX - bounds.left, event.clientY - bounds.top)
    }
  }
}

function allowItemDrop(event: DragEvent) {
  if (draggedItemID.value && !isFiltered.value && !event.dataTransfer?.types.includes('Files')) {
    event.preventDefault()
  }
}

function clearFileDropHighlight(event: DragEvent) {
  // WebView2 reports a null relatedTarget when the drag leaves the window.
  if (!event.relatedTarget && event.dataTransfer?.types.includes('Files')) {
    (event.currentTarget as HTMLElement).classList.remove('file-drop-target-active')
  }
}

async function dropItem(event: DragEvent, targetItem: PDFItem) {
  if (event.dataTransfer?.types.includes('Files')) return // Let Wails handle external files.
  const sourceID = draggedItemID.value
  if (!sourceID || isFiltered.value) return
  event.preventDefault()
  draggedItemID.value = null
  if (sourceID === targetItem.id) return

  const sourceIndex = items.value.findIndex(item => item.id === sourceID)
  const targetIndex = items.value.findIndex(item => item.id === targetItem.id)
  if (sourceIndex < 0 || targetIndex < 0) return

  const targetRow = (event.currentTarget as HTMLElement | null)?.closest('tr')
  const dropAfterTarget = targetRow
    ? event.clientY > targetRow.getBoundingClientRect().top + targetRow.getBoundingClientRect().height / 2
    : false
  let destinationIndex = targetIndex + (dropAfterTarget ? 1 : 0)
  if (sourceIndex < destinationIndex) destinationIndex -= 1
  if (destinationIndex === sourceIndex) return
  try {
    const direction = destinationIndex > sourceIndex ? 1 : -1
    for (let index = sourceIndex; index !== destinationIndex; index += direction) {
      await MovePDF(sourceID, direction)
    }
    items.value = (await ListPDFs()) ?? []
  } catch (error) {
    draggedItemID.value = null
    showError(error)
    await loadItems(true)
  }
}

function revokePreviewImage() {
  if (previewImageUrl.value) {
    URL.revokeObjectURL(previewImageUrl.value)
    previewImageUrl.value = ''
  }
  previewImageNatural.value = null
}

async function openPreview(item: PDFItem) {
  revokePreviewImage()
  void previewLoadingTask?.destroy()
  previewLoadingTask = null

  previewItem.value = item
  previewRotation.value = item.rotation
  previewPDF.value = null
  previewPage.value = 1
  previewTotalPages.value = item.mediaType === 'image' ? 1 : 0
  previewLoading.value = true
  try {
    const base64 = await GetPDFData(item.id)
    if (base64 === null) throw new Error('文件内容为空')

    if (item.mediaType === 'image') {
      const url = base64ToObjectUrl(base64, mimeTypeForFilename(item.name))
      await new Promise<void>((resolve, reject) => {
        const img = new Image()
        img.onload = () => {
          previewImageNatural.value = { width: img.naturalWidth, height: img.naturalHeight }
          previewImageUrl.value = url
          resolve()
        }
        img.onerror = () => {
          URL.revokeObjectURL(url)
          reject(new Error('无法解码图片文件'))
        }
        img.src = url
      })
      return
    }

    const bytes = base64ToBytes(base64)
    previewLoadingTask = pdfjsLib.getDocument({ data: bytes })
    const pdf = await previewLoadingTask.promise
    previewPDF.value = pdf
    previewTotalPages.value = pdf.numPages
    await nextTick()
    await renderPreviewPage(pdf, 1)
  } catch (error) {
    showError(error)
    revokePreviewImage()
    previewItem.value = null
  } finally {
    previewLoading.value = false
  }
}

async function renderPreviewPage(pdf: pdfjsLib.PDFDocumentProxy, pageNumber: number) {
  const page = await pdf.getPage(pageNumber)
  const canvas = previewCanvas.value
  if (!canvas) return
  const context = canvas.getContext('2d')
  if (!context) return

  const baseViewport = page.getViewport({ scale: 1, rotation: page.rotate + previewRotation.value })
  const maxWidth = Math.max(320, Math.min(window.innerWidth - 160, 1080))
  const maxHeight = Math.max(300, window.innerHeight - 210)
  const scale = Math.min(maxWidth / baseViewport.width, maxHeight / baseViewport.height)
  const viewport = page.getViewport({ scale, rotation: page.rotate + previewRotation.value })
  const dpr = window.devicePixelRatio || 1

  canvas.width = Math.floor(viewport.width * dpr)
  canvas.height = Math.floor(viewport.height * dpr)
  canvas.style.width = `${Math.floor(viewport.width)}px`
  canvas.style.height = `${Math.floor(viewport.height)}px`
  await page.render({
    canvas,
    canvasContext: context,
    viewport,
    transform: dpr !== 1 ? [dpr, 0, 0, dpr, 0, 0] : undefined
  }).promise
}

async function changePreviewPage(delta: number) {
  const pdf = previewPDF.value
  if (!pdf) return
  const next = Math.max(1, Math.min(previewTotalPages.value, previewPage.value + delta))
  if (next === previewPage.value) return
  previewLoading.value = true
  try {
    await renderPreviewPage(pdf, next)
    previewPage.value = next
  } catch (error) {
    showError(error)
  } finally {
    previewLoading.value = false
  }
}

async function rotatePreview(direction: number) {
  if (!previewItem.value) return
  previewRotation.value = (previewRotation.value + direction + 360) % 360
  if (previewItem.value.mediaType === 'image') return
  if (!previewPDF.value) return
  previewLoading.value = true
  try {
    await renderPreviewPage(previewPDF.value, previewPage.value)
  } catch (error) {
    showError(error)
  } finally {
    previewLoading.value = false
  }
}

function closePreview() {
  void previewLoadingTask?.destroy()
  previewLoadingTask = null
  previewPDF.value = null
  revokePreviewImage()
  previewItem.value = null
}

async function loadScreens() {
  try {
    screens.value = (await ListScreens()) ?? []
    selectedScreenId.value = screens.value.find(screen => !screen.isPrimary)?.id ?? screens.value[0]?.id ?? ''
  } catch (error) {
    showError(error)
  }
}

async function startPlayback(screenId: string) {
  await flushPendingSaves()
  if (enabledCount.value === 0) {
    showError('请先启用至少一个文件')
    return
  }
  try {
    await OpenPlaybackWindow(screenId)
  } catch (error) {
    showError(error)
  }
}

function sendRemoteCommand(action: string, value = '') {
  void SendPlaybackCommand(action, value).catch(showError)
}

function onRemoteFitModeChange() {
  sendRemoteCommand('fitMode', remoteFitMode.value)
}

function applyPlaybackState(state: PlaybackState | null | undefined) {
  if (!state) return
  remoteState.value = state
  if (state.fitMode) {
    remoteFitMode.value = state.fitMode as FitMode
  }
}

function onGlobalKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    if (pendingDeleteItem.value) pendingDeleteItem.value = null
    else if (previewItem.value) closePreview()
    return
  }
  if (!previewItem.value || previewLoading.value) return
  if (previewItem.value.mediaType !== 'image') {
    if (event.key === 'ArrowLeft') void changePreviewPage(-1)
    else if (event.key === 'ArrowRight') void changePreviewPage(1)
  }
  if (event.key.toLowerCase() === 'r') void rotatePreview(90)
}

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
  unsubscribeFileDrop = Events.On('media:files-dropped', ev => {
    const result = ev.data as { added?: number; count?: number; error?: string }
    if (result.error) {
      showError(result.error)
      return
    }
    void loadItems(true)
    const added = result.added ?? 0
    const count = result.count ?? 0
    showSuccess(added > 0
      ? `已从拖放的 ${count} 个文件中添加 ${added} 个到列表（不支持或重复的文件已跳过）`
      : '没有新增文件；不支持的格式或已在列表中的文件会被跳过')
  })
  unsubscribePlaybackState = Events.On('playback:state', ev => {
    applyPlaybackState(ev.data as PlaybackState)
  })
  void GetPlaybackState().then(applyPlaybackState).catch(() => {})
  void loadItems()
  void loadScreens()
  void loadPlaybackSettings()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  unsubscribePlaybackState?.()
  unsubscribePlaybackState = null
  unsubscribeFileDrop?.()
  unsubscribeFileDrop = null
  if (toastTimer) clearTimeout(toastTimer)
  if (saveHintTimer) clearTimeout(saveHintTimer)
  for (const timer of saveTimers.values()) clearTimeout(timer)
  saveTimers.clear()
  revokePreviewImage()
  void previewLoadingTask?.destroy()
  previewLoadingTask = null
})
</script>

<template>
  <div class="app-shell" data-file-drop-target @dragleave="clearFileDropHighlight">
    <div class="file-drop-overlay" aria-hidden="true">
      <span>松开鼠标，将 PDF 或图片加入播放列表</span>
    </div>
    <header class="topbar">
      <div class="brand">
        <img class="brand-mark" src="/appicon.png" alt="PDFLoopPlayer 图标" />
        <div class="brand-meta">
          <span class="brand-title">PDFLoopPlayer</span>
          <span class="status-chip"><span class="status-dot"></span>本地就绪</span>
        </div>
      </div>

      <div class="topbar-right">
        <div class="stats-pill" aria-label="播放列表概览">
          <span>文件 <strong>{{ items.length }}</strong></span>
          <span class="stats-sep">/</span>
          <span>已启用 <strong>{{ enabledCount }}</strong></span>
          <span class="stats-sep">/</span>
          <span>共 <strong>{{ formatSize(totalSize) }}</strong></span>
        </div>

        <button class="btn btn-subtle" :disabled="loading" title="刷新列表" @click="loadItems(false)">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M21 12a9 9 0 1 1-2.64-6.36" />
            <path d="M21 3v6h-6" />
          </svg>
          刷新
        </button>

        <button
          class="btn btn-subtle"
          :aria-label="theme === 'dark' ? '切换到亮色主题' : '切换到暗色主题'"
          :title="theme === 'dark' ? '切换到亮色主题' : '切换到暗色主题'"
          @click="toggleTheme"
        >
          <svg v-if="theme === 'dark'" viewBox="0 0 24 24" aria-hidden="true">
            <circle cx="12" cy="12" r="4" />
            <path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5" />
          </svg>
          <svg v-else viewBox="0 0 24 24" aria-hidden="true">
            <path d="M20.9 13.35A9 9 0 0 1 10.65 3.1 9 9 0 1 0 20.9 13.35Z" />
          </svg>
          {{ theme === 'dark' ? '亮色' : '暗色' }}
        </button>
      </div>
    </header>

    <main class="workspace">
      <section class="command-deck">
        <div class="deck-card">
          <div class="deck-header">
            <span class="deck-title">循环播放与投屏</span>
            <span class="deck-hint">
              {{ screens.length < 2 ? '当前仅检测到 1 个显示器，接入副屏后可点刷新' : `已检测到 ${screens.length} 个显示器` }}
            </span>
          </div>
          <div class="deck-row">
            <button class="btn btn-primary" :disabled="enabledCount === 0" @click="startPlayback('current')">
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <polygon points="6 4 20 12 6 20 6 4" fill="currentColor" stroke="none" />
              </svg>
              当前屏幕全屏
            </button>
            <div class="screen-picker">
              <select v-model="selectedScreenId" class="select-control" aria-label="选择播放显示器">
                <option v-for="screen in screens" :key="screen.id" :value="screen.id">
                  {{ screen.name }}{{ screen.isPrimary ? '（主屏）' : '' }}
                </option>
              </select>
              <button
                class="btn btn-secondary"
                :disabled="enabledCount === 0 || !selectedScreenId"
                @click="startPlayback(selectedScreenId)"
              >
                指定屏播放
              </button>
              <button class="icon-btn icon-btn-outline" title="刷新显示器列表" aria-label="刷新显示器列表" @click="loadScreens">
                <svg viewBox="0 0 24 24" aria-hidden="true">
                  <path d="M21 12a9 9 0 1 1-2.64-6.36" />
                  <path d="M21 3v6h-6" />
                </svg>
              </button>
            </div>
          </div>
          <div class="playback-prefs-row">
            <div class="pref-item">
              <span class="pref-label">播放方式</span>
              <div class="segmented" role="group" aria-label="播放方式">
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: playMode === 'sequential' }"
                  :aria-pressed="playMode === 'sequential'"
                  @click="savePlaybackSettings('sequential', repeatMode)"
                >
                  顺序播放
                </button>
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: playMode === 'random' }"
                  :aria-pressed="playMode === 'random'"
                  @click="savePlaybackSettings('random', repeatMode)"
                >
                  随机播放
                </button>
              </div>
            </div>

            <div class="pref-item">
              <span class="pref-label">播放次数</span>
              <div class="segmented" role="group" aria-label="播放次数">
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: repeatMode === 'loop' }"
                  :aria-pressed="repeatMode === 'loop'"
                  @click="savePlaybackSettings(playMode, 'loop')"
                >
                  循环播放
                </button>
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: repeatMode === 'once' }"
                  :aria-pressed="repeatMode === 'once'"
                  @click="savePlaybackSettings(playMode, 'once')"
                >
                  播放一次
                </button>
              </div>
            </div>
          </div>
        </div>

        <div class="deck-card">
          <div class="deck-header">
            <span class="deck-title">导入文件</span>
            <span class="deck-hint">支持 PDF 与常见图片格式；可将文件从资源管理器拖入窗口</span>
          </div>
          <div class="deck-row">
            <button class="btn btn-secondary" :disabled="loading" @click="addPDFs">
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
                <path d="M14 2v6h6M12 18v-6M9 15h6" />
              </svg>
              添加文件
            </button>
            <button class="btn btn-secondary" :disabled="loading" @click="addFolder">
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
              </svg>
              选文件夹
            </button>
            <div class="folder-input-group">
              <input
                v-model="folderPath"
                class="input-control"
                placeholder="输入目录路径，如 D:\资料\公告"
                @keyup.enter="scanTypedFolder"
              />
              <button class="btn btn-subtle" :disabled="loading" @click="scanTypedFolder">扫描</button>
            </div>
          </div>
        </div>
      </section>

      <section class="playlist-card">
        <div class="playlist-header">
          <div class="playlist-title-group">
            <h2>播放列表</h2>
            <span class="badge-count">{{ enabledCount }} / {{ items.length }} 已启用</span>
            <span v-if="saveHint" class="autosave-hint" :class="{ saving: isSaving }">{{ saveHint }}</span>
            <span v-else class="autosave-hint">调整规则或旋转后将自动保存</span>
          </div>

          <div class="search-box">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <circle cx="11" cy="11" r="7" />
              <path d="m20 20-3.5-3.5" />
            </svg>
            <input v-model="filterText" class="input-control" placeholder="搜索文件名或路径" />
            <button v-if="filterText" class="search-clear" title="清空搜索" aria-label="清空搜索" @click="filterText = ''">×</button>
          </div>
        </div>

        <div v-if="loading && items.length === 0" class="empty-state">
          <strong>正在加载播放列表…</strong>
        </div>

        <div v-else-if="filteredItems.length === 0" class="empty-state">
          <div class="empty-badge">PDF / IMG</div>
          <strong>{{ items.length ? '没有匹配的文件' : '播放列表还是空的' }}</strong>
          <span>{{ items.length ? '尝试更换或清空搜索关键词' : '将 PDF 或图片拖到窗口内，或点击“添加文件”导入' }}</span>
          <div class="empty-actions">
            <button v-if="!items.length" class="btn btn-primary" @click="addPDFs">添加第一个文件</button>
            <button v-else class="btn btn-secondary" @click="filterText = ''">清空搜索</button>
          </div>
        </div>

        <div v-else class="table-wrap">
          <table class="playlist-table">
            <thead>
              <tr>
                <th class="col-order">#</th>
                <th>文件</th>
                <th>播放时长</th>
                <th>旋转角度</th>
                <th>启用</th>
                <th class="col-actions">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(item, index) in filteredItems"
                :key="item.id"
                :class="{ 'row-disabled': !item.enabled, 'row-dragging': draggedItemID === item.id }"
                @dragover="allowItemDrop"
                @drop="dropItem($event, item)"
              >
                <td class="col-order">
                  <div class="order-cell">
                    <button
                      class="drag-handle"
                      type="button"
                      :draggable="!isFiltered"
                      :disabled="isFiltered"
                      :title="isFiltered ? '清空搜索后可拖动排序' : '拖动以调整顺序'"
                      :aria-label="`拖动 ${item.name} 调整顺序`"
                      @dragstart.stop="startItemDrag($event, item)"
                      @dragend="draggedItemID = null"
                    >
                      <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="5" cy="4" r="1"/><circle cx="11" cy="4" r="1"/><circle cx="5" cy="8" r="1"/><circle cx="11" cy="8" r="1"/><circle cx="5" cy="12" r="1"/><circle cx="11" cy="12" r="1"/></svg>
                    </button>
                    <span class="order-num">{{ String(index + 1).padStart(2, '0') }}</span>
                  </div>
                </td>
                <td>
                  <div class="file-cell">
                    <div class="pdf-badge" :class="{ 'media-badge-image': item.mediaType === 'image' }">
                      {{ getExtensionBadge(item.name, item.mediaType) }}
                    </div>
                    <div class="file-meta">
                      <span class="file-name" :title="item.name">{{ item.name }}</span>
                      <div class="file-sub">
                        <span class="file-path" :title="item.path">{{ item.path }}</span>
                        <span class="file-size">{{ formatSize(item.fileSize) }}</span>
                      </div>
                    </div>
                  </div>
                </td>
                <td>
                  <div v-if="item.mediaType === 'image'" class="timing-group">
                    <span class="image-duration-label">图片停留</span>
                    <label class="duration-box">
                      <input
                        v-model.number="item.pageDuration"
                        type="number"
                        min="1"
                        max="3600"
                        aria-label="图片停留秒数"
                        @input="scheduleSave(item)"
                        @change="saveSettings(item)"
                        @keyup.enter="saveSettings(item)"
                      />
                      <span>秒/张</span>
                    </label>
                  </div>
                  <div v-else class="timing-group">
                    <select v-model="item.timingMode" class="select-control" aria-label="计时模式" @change="saveSettings(item)">
                      <option value="page">每页停留</option>
                      <option value="document">总时长</option>
                    </select>
                    <label v-if="item.timingMode === 'page'" class="duration-box">
                      <input
                        v-model.number="item.pageDuration"
                        type="number"
                        min="1"
                        max="3600"
                        aria-label="每页停留秒数"
                        @input="scheduleSave(item)"
                        @change="saveSettings(item)"
                        @keyup.enter="saveSettings(item)"
                      />
                      <span>秒/页</span>
                    </label>
                    <label v-else class="duration-box">
                      <input
                        v-model.number="item.totalDuration"
                        type="number"
                        min="1"
                        max="86400"
                        aria-label="整个文件播放秒数"
                        @input="scheduleSave(item)"
                        @change="saveSettings(item)"
                        @keyup.enter="saveSettings(item)"
                      />
                      <span>秒/文件</span>
                    </label>
                  </div>
                </td>
                <td>
                  <select
                    v-model.number="item.rotation"
                    class="select-control rotation-select"
                    aria-label="PDF 旋转角度"
                    @change="saveSettings(item)"
                  >
                    <option :value="0">0°（不旋转）</option>
                    <option :value="90">顺时针 90°</option>
                    <option :value="180">180°</option>
                    <option :value="270">顺时针 270°</option>
                  </select>
                </td>
                <td>
                  <label class="switch" :title="item.enabled ? '点击停用' : '点击启用'">
                    <input v-model="item.enabled" type="checkbox" @change="saveSettings(item)" />
                    <span class="slider"></span>
                  </label>
                </td>
                <td>
                  <div class="row-actions">
                    <button
                      class="icon-btn"
                      :title="isFiltered ? '清空搜索后可调整顺序' : '上移'"
                      aria-label="上移"
                      :disabled="index === 0 || isFiltered"
                      @click="moveItem(item, -1)"
                    >
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="m18 15-6-6-6 6" />
                      </svg>
                    </button>
                    <button
                      class="icon-btn"
                      :title="isFiltered ? '清空搜索后可调整顺序' : '下移'"
                      aria-label="下移"
                      :disabled="index === filteredItems.length - 1 || isFiltered"
                      @click="moveItem(item, 1)"
                    >
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="m6 9 6 6 6-6" />
                      </svg>
                    </button>
                    <button class="icon-btn" title="预览文件" @click="openPreview(item)">
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z" />
                        <circle cx="12" cy="12" r="3" />
                      </svg>
                      预览
                    </button>
                    <button class="icon-btn icon-btn-danger" title="从播放列表移除" aria-label="从播放列表移除" @click="askRemoveItem(item)">
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6" />
                      </svg>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <footer class="app-footer">
        <span>
          PDFLoopPlayer v{{ appVersion }} · 作者
          <a href="https://github.com/userfhy" @click.prevent="openExternalLink('https://github.com/userfhy')">userfhy</a>
          ·
          <a href="https://github.com/userfhy/PDFLoopPlayer" @click.prevent="openExternalLink('https://github.com/userfhy/PDFLoopPlayer')">GitHub</a>
          ·
          <a href="https://github.com/userfhy/PDFLoopPlayer/blob/main/LICENSE" @click.prevent="openExternalLink('https://github.com/userfhy/PDFLoopPlayer/blob/main/LICENSE')">MIT License</a>
        </span>
        <span>本地数据库保存播放列表与参数，原始 PDF 与图片保留在原路径</span>
      </footer>
    </main>

    <section v-if="remoteState.active && remoteState.remote" class="remote-dock" aria-label="副屏播放控制栏">
      <div class="remote-progress-track">
        <div class="remote-progress-bar" :style="{ width: `${remoteState.progress}%` }"></div>
      </div>
      <div class="remote-dock-inner">
        <div class="remote-info">
          <div class="remote-heading">
            <span class="remote-screen-tag">
              <span class="status-dot"></span>
              正在投屏：{{ remoteState.screenName || '副屏' }}
            </span>
            <strong class="remote-title" :title="remoteState.itemName">{{ remoteState.itemName || '准备播放…' }}</strong>
          </div>
          <div class="remote-meta">
            <span v-if="remoteState.totalItems > 0">
              文件 {{ remoteState.itemIndex }}/{{ remoteState.totalItems }}
              · {{ remoteState.mediaType === 'image' ? '图片' : `第 ${remoteState.pageNumber} / ${remoteState.totalPages} 页` }}
              · {{ remoteState.playMode === 'random' ? '随机' : '顺序' }}
              · {{ remoteState.repeatMode === 'once' ? '单次' : '循环' }}
            </span>
            <span v-if="remoteState.errorMessage">{{ remoteState.errorMessage }}</span>
            <span class="remote-countdown">
              {{ remoteState.paused ? '已暂停' : `${remoteState.secondsLeft}s 后切换` }}
            </span>
          </div>
        </div>

        <div class="remote-controls">
          <select v-model="remoteFitMode" class="select-control" aria-label="投屏页面显示模式" @change="onRemoteFitModeChange">
            <option value="fit">自适应（完整）</option>
            <option value="fill">铺满全屏</option>
            <option value="stretch">拉伸铺满</option>
            <option value="width">适应宽度</option>
            <option value="height">适应高度</option>
          </select>

          <button class="btn btn-secondary" title="上一页 / 上一张" @click="sendRemoteCommand('prev')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m15 18-6-6 6-6" />
            </svg>
            上一页
          </button>

          <button class="btn btn-primary" title="暂停 / 继续" @click="sendRemoteCommand('togglePause')">
            <svg v-if="remoteState.paused" viewBox="0 0 24 24" aria-hidden="true">
              <polygon points="7 5 19 12 7 19 7 5" fill="currentColor" stroke="none" />
            </svg>
            <svg v-else viewBox="0 0 24 24" aria-hidden="true">
              <rect x="6" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
              <rect x="14" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
            </svg>
            {{ remoteState.paused ? '继续' : '暂停' }}
          </button>

          <button class="btn btn-secondary" title="下一页 / 下一张" @click="sendRemoteCommand('next')">
            下一页
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m9 18 6-6-6-6" />
            </svg>
          </button>

          <button class="icon-btn icon-btn-outline" title="逆时针旋转 90°" aria-label="左旋转 90°" @click="sendRemoteCommand('rotateLeft')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
            </svg>
          </button>

          <button class="icon-btn icon-btn-outline" title="顺时针旋转 90°" aria-label="右旋转 90°" @click="sendRemoteCommand('rotateRight')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M21 12a9 9 0 1 1-3-6.7L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>

          <button class="btn btn-danger" title="结束投屏播放" @click="sendRemoteCommand('exit')">结束播放</button>
        </div>
      </div>
    </section>

    <div class="toast-stack" :class="{ 'with-remote-dock': remoteState.active && remoteState.remote }" aria-live="polite">
      <div v-if="errorMessage" class="toast toast-error">
        <span>{{ errorMessage }}</span>
        <button class="toast-close" aria-label="关闭提示" @click="clearNotice">×</button>
      </div>
      <div v-if="successMessage" class="toast toast-success">
        <span>{{ successMessage }}</span>
        <button class="toast-close" aria-label="关闭提示" @click="clearNotice">×</button>
      </div>
    </div>

    <div v-if="pendingDeleteItem" class="modal-overlay" @click.self="pendingDeleteItem = null">
      <div class="confirm-dialog" role="dialog" aria-modal="true" aria-labelledby="confirm-title">
        <h3 id="confirm-title">移除播放列表项</h3>
        <p>确定从播放列表中移除「{{ pendingDeleteItem.name }}」吗？仅移除播放记录，不会删除硬盘上的原始文件。</p>
        <div class="confirm-actions">
          <button class="btn btn-secondary" @click="pendingDeleteItem = null">取消</button>
          <button class="btn btn-danger" @click="confirmRemoveItem">确认移除</button>
        </div>
      </div>
    </div>

    <div v-if="previewItem" class="modal-overlay" @click.self="closePreview">
      <div class="preview-window" role="dialog" aria-modal="true">
        <header class="preview-header">
          <div class="preview-title">
            <strong>{{ previewItem.name }}</strong>
            <span>{{ previewItem.mediaType === 'image' ? '图片预览' : 'PDF 预览' }}</span>
          </div>
          <button class="icon-btn" aria-label="关闭预览" title="关闭 (Esc)" @click="closePreview">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M18 6 6 18M6 6l12 12" />
            </svg>
          </button>
        </header>
        <div class="preview-content">
          <div v-if="previewLoading" class="preview-loading">正在渲染预览…</div>
          <img
            v-if="previewItem.mediaType === 'image' && previewImageUrl"
            :src="previewImageUrl"
            :alt="previewItem.name"
            class="preview-image"
            :style="previewImageStyle"
          />
          <canvas v-else-if="previewItem.mediaType !== 'image'" ref="previewCanvas"></canvas>
        </div>
        <footer class="preview-footer">
          <button class="btn btn-secondary" :disabled="previewLoading" title="逆时针旋转 90°" @click="rotatePreview(-90)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
            </svg>
            左旋转
          </button>
          <button
            v-if="previewItem.mediaType !== 'image'"
            class="btn btn-secondary"
            :disabled="previewPage <= 1 || previewLoading"
            title="上一页 (←)"
            @click="changePreviewPage(-1)"
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m15 18-6-6 6-6" />
            </svg>
            上一页
          </button>
          <span class="preview-page-info">
            {{ previewItem.mediaType === 'image' ? `图片 · ${previewRotation}°` : `第 ${previewPage} / ${previewTotalPages} 页 · ${previewRotation}°` }}
          </span>
          <button
            v-if="previewItem.mediaType !== 'image'"
            class="btn btn-secondary"
            :disabled="previewPage >= previewTotalPages || previewLoading"
            title="下一页 (→)"
            @click="changePreviewPage(1)"
          >
            下一页
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m9 18 6-6-6-6" />
            </svg>
          </button>
          <button class="btn btn-secondary" :disabled="previewLoading" title="顺时针旋转 90° (R)" @click="rotatePreview(90)">
            右旋转
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M21 12a9 9 0 1 1-3-6.7L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>
        </footer>
      </div>
    </div>
  </div>
</template>
