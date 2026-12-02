<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { Browser, Events } from '@wailsio/runtime'
import { PlaybackCountChanged, PlaybackFileFitModeChanged } from '../bindings/events'
import type { PDFItem, PlaybackBookmark, PlaybackState, ScreenOption } from '../bindings/github.com/userfhy/PDFLoopPlayer/models'
import {
  DeletePDF,
  GetPDFData,
  GetPlaybackBookmark,
  GetPlaybackSettings,
  GetPlaybackState,
  GetTheme,
  ListPDFs,
  ListScreens,
  MovePDF,
  OpenPlaybackWindow,
  PickFolder,
  PickPDFs,
  ResumePlaybackWindow,
  ScanFolder,
  SendPlaybackCommand,
  SetFileFitMode,
  UpdatePDFSettings,
  UpdatePlaybackSettings,
  UpdatePlaybackTransition,
  SetTheme
} from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'
import {
  base64ToBytes,
  base64ToObjectUrl,
  computeImageStyle,
  fitModeOptions,
  getExtensionBadge,
  isFitMode,
  mimeTypeForFilename,
  resolveFitMode,
  type FitMode
} from './media'
import { changeLanguage, isLanguage, language, t } from './i18n'
import type { MessageKey } from './messages'

import { loadPagedDocument, renderPagedPage, showPageFrame, type PagedDocument, type PagedDocumentTask } from './pagedMedia'

const appVersion = __APP_VERSION__

const items = ref<PDFItem[]>([])
const loading = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const saveHint = ref<MessageKey | ''>('')
const isSaving = ref(false)
const folderPath = ref('')
const previewItem = ref<PDFItem | null>(null)
const previewPage = ref(1)
const previewTotalPages = ref(0)
const previewCanvas = ref<HTMLCanvasElement | null>(null)
const previewContent = ref<HTMLElement | null>(null)
const previewSize = ref({ width: 0, height: 0 })
const globalFitMode = ref<FitMode>('fit')
const previewFitMode = computed(() => resolveFitMode(previewItem.value?.fitMode, globalFitMode.value))
let previewSequence = 0
let previewRedrawPending = false
const previewLoading = ref(false)
const previewRotation = ref(0)
const previewDocument = shallowRef<PagedDocument | null>(null)
const previewImageUrl = ref('')
const previewImageNatural = ref<{ width: number; height: number } | null>(null)
let previewLoadingTask: PagedDocumentTask | null = null
const pendingDeleteItem = ref<PDFItem | null>(null)
const filterText = ref('')
const screens = ref<ScreenOption[]>([])
const selectedScreenId = ref('')
type PlayMode = 'sequential' | 'random'
type RepeatMode = 'loop' | 'once'
type Transition = 'none' | 'fade' | 'slide' | 'zoom'
const playMode = ref<PlayMode>('sequential')
const repeatMode = ref<RepeatMode>('loop')
const transition = ref<Transition>('fade')
const transitionDuration = ref(500)
let playbackSettingsSavePromise: Promise<void> | null = null
const startingPlayback = ref(false)
const bookmarkLoading = ref(false)
const playbackBookmark = ref<PlaybackBookmark | null>(null)
const bookmarkItem = computed(() => items.value.find(item => item.id === playbackBookmark.value?.itemId))
let bookmarkRequest = 0
const remoteState = ref<PlaybackState>({
  revision: 0,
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
let unsubscribePlaybackCount: (() => void) | null = null
let unsubscribeFileFitMode: (() => void) | undefined
let unsubscribeFileDrop: (() => void) | null = null

const previewImageStyle = computed(() => {
  if (!previewImageNatural.value) return undefined
  const { width, height } = previewSize.value
  if (!width || !height) return undefined
  return computeImageStyle(
    previewImageNatural.value.width,
    previewImageNatural.value.height,
    previewRotation.value,
    width,
    height,
    height,
    previewFitMode.value,
    32
  )
})

let toastTimer: ReturnType<typeof setTimeout> | undefined
let saveHintTimer: ReturnType<typeof setTimeout> | undefined
const saveTimers = new Map<string, ReturnType<typeof setTimeout>>()
const inFlightSaves = new Map<string, Promise<void>>()
const fitModeSaves = shallowRef(new Map<string, Promise<void>>())

type Theme = 'dark' | 'light'
const languageSaving = ref(false)
const theme = ref<Theme>('light')
const themeSaving = ref(false)
document.documentElement.dataset.theme = theme.value

function openExternalLink(url: string) {
  void Browser.OpenURL(url).catch(showError)
}

async function persistLanguage(next: unknown) {
  if (!isLanguage(next) || next === language.value || languageSaving.value) return

  languageSaving.value = true
  try {
    await changeLanguage(next)
    clearNotice()
  } catch (error) {
    showError(error)
  } finally {
    languageSaving.value = false
  }
}

function onLanguageChange(event: Event) {
  void persistLanguage((event.currentTarget as HTMLSelectElement).value)
}

function toggleLanguage() {
  void persistLanguage(language.value === 'en' ? 'zh-CN' : 'en')
}

async function loadTheme() {
  try {
    const savedTheme = await GetTheme()
    theme.value = savedTheme === 'dark' ? 'dark' : 'light'
    document.documentElement.dataset.theme = theme.value
  } catch (error) {
    showError(error)
  }
}

async function toggleTheme() {
  if (themeSaving.value) return
  const previousTheme = theme.value
  const nextTheme: Theme = previousTheme === 'dark' ? 'light' : 'dark'
  theme.value = nextTheme
  document.documentElement.dataset.theme = nextTheme
  themeSaving.value = true
  try {
    await SetTheme(nextTheme)
  } catch (error) {
    theme.value = previousTheme
    document.documentElement.dataset.theme = previousTheme
    showError(error)
  } finally {
    themeSaving.value = false
  }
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
      showSuccess(t('addedFiles', { count: items.value.length - prevCount }))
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
      showSuccess(t('scanAdded', { count: items.value.length - prevCount }))
    } else {
      showSuccess(t('scanComplete'))
    }
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function scanTypedFolder() {
  if (!folderPath.value.trim()) {
    showError(t('enterFolder'))
    return
  }
  loading.value = true
  clearNotice()
  try {
    const prevCount = items.value.length
    items.value = (await ScanFolder(folderPath.value.trim())) ?? []
    const added = Math.max(0, items.value.length - prevCount)
    showSuccess(added > 0 ? t('scanAdded', { count: added }) : t('scanComplete'))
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
  saveHint.value = 'saving'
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
      saveHint.value = 'saved'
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

function saveFileFitMode(item: PDFItem, event: Event) {
  const select = event.currentTarget as HTMLSelectElement
  const mode = select.value
  if ((mode !== 'inherit' && !isFitMode(mode)) || fitModeSaves.value.has(item.id)) return
  const previous = item.fitMode
  item.fitMode = mode
  const task = SetFileFitMode(item.id, mode).catch(error => {
    if (item.fitMode === mode) item.fitMode = previous
    showError(error)
  }).finally(() => {
    const next = new Map(fitModeSaves.value)
    next.delete(item.id)
    fitModeSaves.value = next
  })
  fitModeSaves.value = new Map(fitModeSaves.value).set(item.id, task)
}

function scheduleSave(item: PDFItem) {
  const existingTimer = saveTimers.get(item.id)
  if (existingTimer) clearTimeout(existingTimer)
  const rawValue = item.timingMode === 'page' ? item.pageDuration : item.totalDuration
  if (String(rawValue ?? '').trim() === '') {
    saveHint.value = 'pendingSave'
    return
  }
  saveHint.value = 'pendingSave'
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
  await Promise.all(fitModeSaves.value.values())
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
      if (isFitMode(settings.fitMode)) globalFitMode.value = settings.fitMode
      if (['none', 'fade', 'slide', 'zoom'].includes(settings.transition)) transition.value = settings.transition as Transition
      if ([300, 500, 800].includes(settings.transitionDuration)) transitionDuration.value = settings.transitionDuration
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
  saveHint.value = 'saving'

  const task = (async () => {
    try {
      await UpdatePlaybackSettings(nextPlayMode, nextRepeatMode)
      saveHint.value = 'saved'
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

async function saveTransitionSettings(event: Event) {
  const form = event.currentTarget as HTMLFormElement
  const nextTransition = (form.elements.namedItem('transition') as HTMLSelectElement).value as Transition
  const nextDuration = Number((form.elements.namedItem('transitionDuration') as HTMLSelectElement).value)
  const previousTransition = transition.value
  const previousDuration = transitionDuration.value
  transition.value = nextTransition
  transitionDuration.value = nextDuration
  try {
    await UpdatePlaybackTransition(nextTransition, nextDuration)
    showSuccess(t('transitionSaved'))
  } catch (error) {
    transition.value = previousTransition
    transitionDuration.value = previousDuration
    showError(error)
  }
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
    showSuccess(t('removedFile', { name: item.name }))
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
  const sequence = ++previewSequence
  previewRedrawPending = false
  revokePreviewImage()
  void previewLoadingTask?.destroy()
  previewLoadingTask = null

  previewItem.value = item
  previewRotation.value = item.rotation
  previewDocument.value = null
  previewPage.value = 1
  previewTotalPages.value = item.mediaType === 'image' ? 1 : 0
  previewLoading.value = true
  try {
    const [base64, settings] = await Promise.all([
      GetPDFData(item.id),
      isFitMode(item.fitMode) ? undefined : GetPlaybackSettings().catch(() => undefined)
    ])
    if (sequence !== previewSequence) return
    if (isFitMode(settings?.fitMode)) globalFitMode.value = settings.fitMode
    if (base64 === null) throw new Error(t('emptyFile'))

    if (item.mediaType === 'image') {
      const url = base64ToObjectUrl(base64, mimeTypeForFilename(item.name))
      await new Promise<void>((resolve, reject) => {
        const img = new Image()
        img.onload = () => {
          if (sequence !== previewSequence) {
            URL.revokeObjectURL(url)
            resolve()
            return
          }
          previewImageNatural.value = { width: img.naturalWidth, height: img.naturalHeight }
          previewImageUrl.value = url
          resolve()
        }
        img.onerror = () => {
          URL.revokeObjectURL(url)
          reject(new Error(t('invalidImage')))
        }
        img.src = url
      })
      return
    }

    previewLoadingTask = loadPagedDocument(base64ToBytes(base64), item.mediaType)
    const source = await previewLoadingTask.promise
    if (sequence !== previewSequence) return
    previewDocument.value = source
    previewTotalPages.value = source.numPages
    await nextTick()
    await renderPreviewPage(source, 1)
  } catch (error) {
    if (sequence !== previewSequence) return
    showError(error)
    closePreview()
  } finally {
    if (sequence === previewSequence) previewLoading.value = false
  }
}

async function renderPreviewPage(source: PagedDocument, pageNumber: number) {
  const canvas = previewCanvas.value
  const stage = previewContent.value
  if (!canvas || !stage || source !== previewDocument.value) return
  const width = Math.max(1, stage.clientWidth)
  const height = Math.max(1, stage.clientHeight)
  const frame = await renderPagedPage(source, pageNumber, previewRotation.value, previewFitMode.value, width, height)
  if (source === previewDocument.value && canvas === previewCanvas.value && !showPageFrame(canvas, frame)) {
    throw new Error(t('pageRenderFailed'))
  }
}

async function changePreviewPage(delta: number) {
  const source = previewDocument.value
  if (!source || previewLoading.value) return
  const next = Math.max(1, Math.min(previewTotalPages.value, previewPage.value + delta))
  if (next === previewPage.value) return
  previewLoading.value = true
  try {
    await renderPreviewPage(source, next)
    if (source === previewDocument.value) previewPage.value = next
  } catch (error) {
    if (source === previewDocument.value) showError(error)
  } finally {
    if (source === previewDocument.value) previewLoading.value = false
  }
}

async function rotatePreview(direction: number) {
  if (!previewItem.value || previewLoading.value) return
  previewRotation.value = (previewRotation.value + direction + 360) % 360
  await redrawPreview()
}

async function redrawPreview() {
  const source = previewDocument.value
  if (!source) return
  if (previewLoading.value) {
    previewRedrawPending = true
    return
  }
  previewLoading.value = true
  try {
    await renderPreviewPage(source, previewPage.value)
  } catch (error) {
    if (source === previewDocument.value) showError(error)
  } finally {
    if (source === previewDocument.value) previewLoading.value = false
  }
}

watch(previewContent, (stage, _, onCleanup) => {
  if (!stage) return
  const measure = () => {
    const { clientWidth: width, clientHeight: height } = stage
    if (width === previewSize.value.width && height === previewSize.value.height) return
    previewSize.value = { width, height }
    void redrawPreview()
  }
  measure()
  const observer = new ResizeObserver(measure)
  observer.observe(stage)
  onCleanup(() => observer.disconnect())
}, { flush: 'post' })
watch(previewFitMode, redrawPreview)
watch(previewLoading, busy => {
  if (busy || !previewRedrawPending) return
  previewRedrawPending = false
  void redrawPreview()
})

function closePreview() {
  previewSequence++
  previewRedrawPending = false
  previewLoading.value = false
  void previewLoadingTask?.destroy()
  previewLoadingTask = null
  previewDocument.value = null
  revokePreviewImage()
  previewItem.value = null
}

function displayResolution(screen: ScreenOption) {
  return screen.width > 0 && screen.height > 0 ? `${screen.width} × ${screen.height}` : t('unknownResolution')
}

async function loadScreens() {
  try {
    screens.value = (await ListScreens()) ?? []
    if (!screens.value.some(screen => screen.id === selectedScreenId.value)) {
      selectedScreenId.value = screens.value.find(screen => !screen.isPrimary)?.id ?? screens.value[0]?.id ?? ''
    }
  } catch (error) {
    showError(error)
  }
}

async function loadPlaybackBookmark() {
  const request = ++bookmarkRequest
  bookmarkLoading.value = true
  try {
    const bookmark = await GetPlaybackBookmark()
    if (request === bookmarkRequest) playbackBookmark.value = bookmark
  } catch (error) {
    if (request === bookmarkRequest) {
      playbackBookmark.value = null
      showError(error)
    }
  } finally {
    if (request === bookmarkRequest) bookmarkLoading.value = false
  }
}

async function startPlayback(screenId: string, resume = false) {
  if (startingPlayback.value || (resume && (remoteState.value.active || bookmarkLoading.value))) return
  startingPlayback.value = true
  try {
    await flushPendingSaves()
    if (resume) {
      await ResumePlaybackWindow(screenId)
    } else if (enabledCount.value > 0) {
      await OpenPlaybackWindow(screenId)
    } else {
      showError(t('enableAtLeastOne'))
    }
  } catch (error) {
    showError(error)
  } finally {
    startingPlayback.value = false
  }
}

function sendRemoteCommand(action: string, value = '') {
  void SendPlaybackCommand(action, value).catch(showError)
}

function onRemoteFitModeChange() {
  sendRemoteCommand('fitMode', remoteFitMode.value)
}

function applyPlaybackState(state: PlaybackState | null | undefined) {
  if (!state || state.revision < remoteState.value.revision) return
  if (!state.active && state.revision > remoteState.value.revision) void loadPlaybackBookmark()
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
      ? t('droppedFiles', { added, total: count })
      : t('noDroppedFiles'))
  })
  unsubscribePlaybackState = Events.On('playback:state', ev => {
    applyPlaybackState(ev.data as PlaybackState)
  })
  unsubscribePlaybackCount = Events.On(PlaybackCountChanged, ({ data }) => {
    const item = items.value.find(entry => entry.id === data.id)
    if (item) item.playCount = Math.max(item.playCount, data.playCount)
  })
  unsubscribeFileFitMode = Events.On(PlaybackFileFitModeChanged, ({ data }) => {
    const item = items.value.find(entry => entry.id === data.id)
    if (item) item.fitMode = data.fitMode
    if (previewItem.value?.id === data.id) previewItem.value.fitMode = data.fitMode
  })
  void GetPlaybackState().then(applyPlaybackState).catch(() => {})
  void loadPlaybackBookmark()
  void loadItems()
  void loadScreens()
  void loadPlaybackSettings()
  void loadTheme()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  unsubscribePlaybackState?.()
  unsubscribePlaybackState = null
  unsubscribePlaybackCount?.()
  unsubscribeFileFitMode?.()
  unsubscribePlaybackCount = null
  unsubscribeFileDrop?.()
  unsubscribeFileDrop = null
  if (toastTimer) clearTimeout(toastTimer)
  if (saveHintTimer) clearTimeout(saveHintTimer)
  for (const timer of saveTimers.values()) clearTimeout(timer)
  saveTimers.clear()
  closePreview()
})
</script>

<template>
  <div class="app-shell" data-file-drop-target @dragleave="clearFileDropHighlight">
    <div class="file-drop-overlay" aria-hidden="true">
      <span>{{ t('releaseToAdd') }}</span>
    </div>
    <header class="topbar">
      <div class="brand">
        <img class="brand-mark" src="/appicon.png" :alt="t('appIcon')" />
        <div class="brand-meta">
          <span class="brand-title">PDFLoopPlayer</span>
          <span class="status-chip"><span class="status-dot"></span>{{ t('localReady') }}</span>
        </div>
      </div>

      <div class="topbar-right">
        <div class="stats-pill" :aria-label="t('playlistSummary')">
          <span>{{ t('files') }} <strong>{{ items.length }}</strong></span>
          <span class="stats-sep">/</span>
          <span>{{ t('enabledTotal') }} <strong>{{ enabledCount }}</strong></span>
          <span class="stats-sep">/</span>
          <span>{{ t('totalSize') }} <strong>{{ formatSize(totalSize) }}</strong></span>
        </div>

        <button class="btn btn-subtle" :disabled="loading" :title="t('refreshList')" @click="loadItems(false)">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M21 12a9 9 0 1 1-2.64-6.36" />
            <path d="M21 3v6h-6" />
          </svg>
          {{ t('refresh') }}
        </button>

        <button
          class="btn btn-subtle"
          :aria-label="theme === 'dark' ? t('lightTheme') : t('darkTheme')"
          :title="theme === 'dark' ? t('lightTheme') : t('darkTheme')"
          :disabled="themeSaving"
          @click="toggleTheme"
        >
          <svg v-if="theme === 'dark'" viewBox="0 0 24 24" aria-hidden="true">
            <circle cx="12" cy="12" r="4" />
            <path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5" />
          </svg>
          <svg v-else viewBox="0 0 24 24" aria-hidden="true">
            <path d="M20.9 13.35A9 9 0 0 1 10.65 3.1 9 9 0 1 0 20.9 13.35Z" />
          </svg>
          {{ theme === 'dark' ? t('light') : t('dark') }}
        </button>

        <div class="language-control">
          <button
            class="language-toggle"
            type="button"
            :aria-label="t('switchLanguage')"
            :title="t('switchLanguage')"
            :disabled="languageSaving"
            @click="toggleLanguage"
          >
            <span :class="{ 'is-active': language === 'en' }">EN</span>
            <span class="language-mark-divider">/</span>
            <span :class="{ 'is-active': language === 'zh-CN' }">中</span>
          </button>
          <select
            class="select-control language-select"
            :aria-label="t('language')"
            :title="t('language')"
            :value="language"
            :disabled="languageSaving"
            @change="onLanguageChange"
          >
            <option value="zh-CN" lang="zh-CN">简体中文</option>
            <option value="en" lang="en">English</option>
          </select>
        </div>
      </div>
    </header>

    <main class="workspace">
      <section class="command-deck">
        <div class="deck-card">
          <div class="deck-header">
            <span class="deck-title">{{ t('playbackAndDisplays') }}</span>
            <span class="deck-hint">
              {{ screens.length === 0 ? t('noDisplays') : screens.length === 1 ? t('singleDisplayHint') : t('displayCount', { count: screens.length }) }}
            </span>
          </div>
          <div class="deck-row">
            <button class="btn btn-primary" :disabled="startingPlayback || enabledCount === 0" @click="startPlayback('current')">
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <polygon points="6 4 20 12 6 20 6 4" fill="currentColor" stroke="none" />
              </svg>
              {{ t('currentScreen') }}
            </button>
            <div class="screen-picker">
              <select v-model="selectedScreenId" class="select-control" :aria-label="t('chooseDisplay')">
                <option v-for="(screen, index) in screens" :key="screen.id" :value="screen.id">
                  {{ screen.name || t('unnamedDisplay', { number: index + 1 }) }}{{ t(screen.isPrimary ? 'primaryDisplay' : 'secondaryDisplaySuffix') }} · {{ displayResolution(screen) }}
                </option>
              </select>
              <button
                class="btn btn-secondary"
                :disabled="startingPlayback || enabledCount === 0 || !selectedScreenId"
                @click="startPlayback(selectedScreenId)"
              >
                {{ t('playOnDisplay') }}
              </button>
              <button class="icon-btn icon-btn-outline" :title="t('refreshDisplays')" :aria-label="t('refreshDisplays')" @click="loadScreens">
                <svg viewBox="0 0 24 24" aria-hidden="true">
                  <path d="M21 12a9 9 0 1 1-2.64-6.36" />
                  <path d="M21 3v6h-6" />
                </svg>
              </button>
            </div>
          </div>
          <ul v-if="screens.length" class="display-resolutions" :aria-label="t('displayResolutions')">
            <li v-for="screen in screens" :key="screen.id" :title="screen.name">
              {{ t(screen.isPrimary ? 'primaryDisplayLabel' : 'secondaryDisplay') }}
              <strong>{{ displayResolution(screen) }}</strong>
            </li>
          </ul>
          <div class="playback-position">
            <div class="playback-position-info">
              <span class="pref-label">{{ t(remoteState.active ? 'currentPlaybackPosition' : 'lastPlaybackPosition') }}</span>
              <template v-if="remoteState.active">
                <template v-if="remoteState.pageNumber > 0">
                  <strong :title="remoteState.itemName">{{ remoteState.itemName }}</strong>
                  <span>{{ remoteState.mediaType === 'image' ? t('image') : t('pagePosition', { current: remoteState.pageNumber, total: remoteState.totalPages }) }}</span>
                  <span>{{ remoteState.paused ? t('pausedWithTime', { seconds: remoteState.secondsLeft }) : t('countdown', { seconds: remoteState.secondsLeft }) }}</span>
                </template>
                <span v-else-if="!remoteState.errorMessage">{{ t('preparing') }}</span>
                <span v-if="remoteState.errorMessage" class="playback-position-error">{{ remoteState.errorMessage }}</span>
              </template>
              <template v-else-if="playbackBookmark">
                <strong :title="bookmarkItem?.name ?? playbackBookmark.itemName">{{ bookmarkItem?.name ?? playbackBookmark.itemName }}</strong>
                <span>{{ playbackBookmark.mediaType === 'image' ? t('image') : t('pagePosition', { current: playbackBookmark.pageNumber, total: playbackBookmark.totalPages }) }}</span>
                <span>{{ t('positionTimeLeft', { seconds: Math.ceil(playbackBookmark.remainingMs / 1000) }) }}</span>
                <span v-if="!loading && !bookmarkItem?.enabled" class="playback-position-error">{{ t('resumeUnavailable') }}</span>
              </template>
              <span v-else>{{ t('noPlaybackPosition') }}</span>
            </div>
            <button
              type="button"
              class="btn btn-secondary"
              :title="t('resumeOnSelectedDisplay')"
              :disabled="startingPlayback || remoteState.active || bookmarkLoading || !bookmarkItem?.enabled"
              @click="startPlayback(selectedScreenId || 'current', true)"
            >
              {{ t('resumeFromLastPosition') }}
            </button>
          </div>
          <div class="playback-prefs-row">
            <div class="pref-item">
              <span class="pref-label">{{ t('playMode') }}</span>
              <div class="segmented" role="group" :aria-label="t('playMode')">
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: playMode === 'sequential' }"
                  :aria-pressed="playMode === 'sequential'"
                  @click="savePlaybackSettings('sequential', repeatMode)"
                >
                  {{ t('playSequential') }}
                </button>
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: playMode === 'random' }"
                  :aria-pressed="playMode === 'random'"
                  @click="savePlaybackSettings('random', repeatMode)"
                >
                  {{ t('playRandom') }}
                </button>
              </div>
            </div>

            <div class="pref-item">
              <span class="pref-label">{{ t('repeatMode') }}</span>
              <div class="segmented" role="group" :aria-label="t('repeatMode')">
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: repeatMode === 'loop' }"
                  :aria-pressed="repeatMode === 'loop'"
                  @click="savePlaybackSettings(playMode, 'loop')"
                >
                  {{ t('playLoop') }}
                </button>
                <button
                  type="button"
                  class="segmented-btn"
                  :class="{ active: repeatMode === 'once' }"
                  :aria-pressed="repeatMode === 'once'"
                  @click="savePlaybackSettings(playMode, 'once')"
                >
                  {{ t('playOnce') }}
                </button>
              </div>
            </div>
            <form class="transition-settings" @change="saveTransitionSettings">
              <label class="pref-item">
                <span class="pref-label">{{ t('transitionEffect') }}</span>
                <select name="transition" class="select-control" v-model="transition">
                  <option value="none">{{ t('transitionNone') }}</option>
                  <option value="fade">{{ t('transitionFade') }}</option>
                  <option value="slide">{{ t('transitionSlide') }}</option>
                  <option value="zoom">{{ t('transitionZoom') }}</option>
                </select>
              </label>
              <label class="pref-item">
                <span class="pref-label">{{ t('transitionDuration') }}</span>
                <select name="transitionDuration" class="select-control" v-model.number="transitionDuration">
                  <option :value="300">300 ms</option>
                  <option :value="500">500 ms</option>
                  <option :value="800">800 ms</option>
                </select>
              </label>
            </form>
          </div>
        </div>

        <div class="deck-card">
          <div class="deck-header">
            <span class="deck-title">{{ t('importFiles') }}</span>
            <span class="deck-hint">{{ t('importHint') }}</span>
          </div>
          <div class="deck-row">
            <button class="btn btn-secondary" :disabled="loading" @click="addPDFs">
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
                <path d="M14 2v6h6M12 18v-6M9 15h6" />
              </svg>
              {{ t('addFiles') }}
            </button>
            <button class="btn btn-secondary" :disabled="loading" @click="addFolder">
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
              </svg>
              {{ t('chooseFolder') }}
            </button>
            <div class="folder-input-group">
              <input
                v-model="folderPath"
                class="input-control"
                :placeholder="t('folderPlaceholder')"
                @keyup.enter="scanTypedFolder"
              />
              <button class="btn btn-subtle" :disabled="loading" @click="scanTypedFolder">{{ t('scan') }}</button>
            </div>
          </div>
        </div>
      </section>

      <section class="playlist-card">
        <div class="playlist-header">
          <div class="playlist-title-group">
            <h2>{{ t('playlist') }}</h2>
            <span class="badge-count">{{ t('enabledCount', { enabled: enabledCount, total: items.length }) }}</span>
            <span v-if="saveHint" class="autosave-hint" :class="{ saving: isSaving }">{{ t(saveHint) }}</span>
            <span v-else class="autosave-hint">{{ t('autosaveHint') }}</span>
          </div>

          <div class="search-box">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <circle cx="11" cy="11" r="7" />
              <path d="m20 20-3.5-3.5" />
            </svg>
            <input v-model="filterText" class="input-control" :placeholder="t('searchFiles')" />
            <button v-if="filterText" class="search-clear" :title="t('clearSearch')" :aria-label="t('clearSearch')" @click="filterText = ''">×</button>
          </div>
        </div>

        <div v-if="loading && items.length === 0" class="empty-state">
          <strong>{{ t('loadingPlaylist') }}</strong>
        </div>

        <div v-else-if="filteredItems.length === 0" class="empty-state">
          <div class="empty-badge">PDF / TXT / IMG</div>
          <strong>{{ items.length ? t('noMatches') : t('emptyPlaylist') }}</strong>
          <span>{{ items.length ? t('searchHint') : t('emptyHint') }}</span>
          <div class="empty-actions">
            <button v-if="!items.length" class="btn btn-primary" @click="addPDFs">{{ t('addFirstFile') }}</button>
            <button v-else class="btn btn-secondary" @click="filterText = ''">{{ t('clearSearch') }}</button>
          </div>
        </div>

        <div v-else class="table-wrap">
          <table class="playlist-table">
            <thead>
              <tr>
                <th class="col-order">#</th>
                <th>{{ t('file') }}</th>
                <th>{{ t('duration') }}</th>
                <th>{{ t('rotation') }}</th>
                <th>{{ t('fileFitMode') }}</th>
                <th class="col-play-count">{{ t('playCount') }}</th>
                <th>{{ t('enabled') }}</th>
                <th class="col-actions">{{ t('actions') }}</th>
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
                      :title="isFiltered ? t('clearSearchToDrag') : t('dragToReorder')"
                      :aria-label="t('dragFileToReorder', { name: item.name })"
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
                    <span class="image-duration-label">{{ t('imageDuration') }}</span>
                    <label class="duration-box">
                      <input
                        v-model.number="item.pageDuration"
                        type="number"
                        min="1"
                        max="3600"
                        :aria-label="t('imageDurationSeconds')"
                        @input="scheduleSave(item)"
                        @change="saveSettings(item)"
                        @keyup.enter="saveSettings(item)"
                      />
                      <span>{{ t('secondsPerImage') }}</span>
                    </label>
                  </div>
                  <div v-else class="timing-group">
                    <select v-model="item.timingMode" class="select-control" :aria-label="t('timingMode')" @change="saveSettings(item)">
                      <option value="page">{{ t('perPage') }}</option>
                      <option value="document">{{ t('totalDuration') }}</option>
                    </select>
                    <label v-if="item.timingMode === 'page'" class="duration-box">
                      <input
                        v-model.number="item.pageDuration"
                        type="number"
                        min="1"
                        max="3600"
                        :aria-label="t('pageDurationSeconds')"
                        @input="scheduleSave(item)"
                        @change="saveSettings(item)"
                        @keyup.enter="saveSettings(item)"
                      />
                      <span>{{ t('secondsPerPage') }}</span>
                    </label>
                    <label v-else class="duration-box">
                      <input
                        v-model.number="item.totalDuration"
                        type="number"
                        min="1"
                        max="86400"
                        :aria-label="t('fileDurationSeconds')"
                        @input="scheduleSave(item)"
                        @change="saveSettings(item)"
                        @keyup.enter="saveSettings(item)"
                      />
                      <span>{{ t('secondsPerFile') }}</span>
                    </label>
                  </div>
                </td>
                <td>
                  <select
                    v-model.number="item.rotation"
                    class="select-control rotation-select"
                    :aria-label="t('fileRotation')"
                    @change="saveSettings(item)"
                  >
                    <option :value="0">{{ t('noRotation') }}</option>
                    <option :value="90">{{ t('clockwise90') }}</option>
                    <option :value="180">180°</option>
                    <option :value="270">{{ t('clockwise270') }}</option>
                  </select>
                </td>
                <td>
                  <select
                    :value="item.fitMode"
                    class="select-control"
                    :aria-label="t('fileFitMode')"
                    :disabled="fitModeSaves.has(item.id)"
                    @change="saveFileFitMode(item, $event)"
                  >
                    <option value="inherit">{{ t('inheritFitMode') }}</option>
                    <option v-for="option in fitModeOptions" :key="option.value" :value="option.value">{{ t(option.label) }}</option>
                  </select>
                </td>
                <td class="col-play-count">{{ item.playCount }}</td>
                <td>
                  <label class="switch" :title="item.enabled ? t('disableFile') : t('enableFile')">
                    <input v-model="item.enabled" type="checkbox" @change="saveSettings(item)" />
                    <span class="slider"></span>
                  </label>
                </td>
                <td>
                  <div class="row-actions">
                    <button
                      class="icon-btn"
                      :title="isFiltered ? t('clearSearchToMove') : t('moveUp')"
                      :aria-label="t('moveUp')"
                      :disabled="index === 0 || isFiltered"
                      @click="moveItem(item, -1)"
                    >
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="m18 15-6-6-6 6" />
                      </svg>
                    </button>
                    <button
                      class="icon-btn"
                      :title="isFiltered ? t('clearSearchToMove') : t('moveDown')"
                      :aria-label="t('moveDown')"
                      :disabled="index === filteredItems.length - 1 || isFiltered"
                      @click="moveItem(item, 1)"
                    >
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="m6 9 6 6 6-6" />
                      </svg>
                    </button>
                    <button class="icon-btn" :title="t('previewFile')" @click="openPreview(item)">
                      <svg viewBox="0 0 24 24" aria-hidden="true">
                        <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z" />
                        <circle cx="12" cy="12" r="3" />
                      </svg>
                      {{ t('preview') }}
                    </button>
                    <button class="icon-btn icon-btn-danger" :title="t('removeFile')" :aria-label="t('removeFile')" @click="askRemoveItem(item)">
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
          PDFLoopPlayer v{{ appVersion }} · {{ t('author') }}
          <a href="https://github.com/userfhy" @click.prevent="openExternalLink('https://github.com/userfhy')">userfhy</a>
          ·
          <a href="https://github.com/userfhy/PDFLoopPlayer" @click.prevent="openExternalLink('https://github.com/userfhy/PDFLoopPlayer')">GitHub</a>
          ·
          <a href="https://github.com/userfhy/PDFLoopPlayer/blob/main/LICENSE" @click.prevent="openExternalLink('https://github.com/userfhy/PDFLoopPlayer/blob/main/LICENSE')">{{ t('license') }}</a>
        </span>
        <span>{{ t('storageHint') }}</span>
      </footer>
    </main>

    <section v-if="remoteState.active && remoteState.remote" class="remote-dock" :aria-label="t('remoteControls')">
      <div class="remote-progress-track">
        <div class="remote-progress-bar" :style="{ transform: `scaleX(${remoteState.progress / 100})` }"></div>
      </div>
      <div class="remote-dock-inner">
        <div class="remote-info">
          <div class="remote-heading">
            <span class="remote-screen-tag">
              <span class="status-dot"></span>
              {{ t('playingOn', { screen: remoteState.screenName || t('secondaryDisplay') }) }}
            </span>
            <strong class="remote-title" :title="remoteState.itemName">{{ remoteState.itemName || t('preparing') }}</strong>
          </div>
          <div class="remote-meta">
            <span v-if="remoteState.totalItems > 0">
              {{ t('filePosition', { current: remoteState.itemIndex, total: remoteState.totalItems }) }}
              · {{ remoteState.mediaType === 'image' ? t('image') : t('pagePosition', { current: remoteState.pageNumber, total: remoteState.totalPages }) }}
              · {{ remoteState.playMode === 'random' ? t('random') : t('sequential') }}
              · {{ remoteState.repeatMode === 'once' ? t('once') : t('loop') }}
            </span>
            <span v-if="remoteState.errorMessage">{{ remoteState.errorMessage }}</span>
            <span class="remote-countdown">
              {{ remoteState.paused ? t('paused') : t('countdown', { seconds: remoteState.secondsLeft }) }}
            </span>
          </div>
        </div>

        <div class="remote-controls">
          <select v-model="remoteFitMode" class="select-control" :aria-label="t('remoteFitMode')" @change="onRemoteFitModeChange">
            <option v-for="option in fitModeOptions" :key="option.value" :value="option.value">{{ t(option.label) }}</option>
          </select>

          <button class="btn btn-secondary" :title="t('previousMedia')" @click="sendRemoteCommand('prev')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m15 18-6-6 6-6" />
            </svg>
            {{ t('previous') }}
          </button>

          <button class="btn btn-primary" :title="t('pauseResume')" @click="sendRemoteCommand('togglePause')">
            <svg v-if="remoteState.paused" viewBox="0 0 24 24" aria-hidden="true">
              <polygon points="7 5 19 12 7 19 7 5" fill="currentColor" stroke="none" />
            </svg>
            <svg v-else viewBox="0 0 24 24" aria-hidden="true">
              <rect x="6" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
              <rect x="14" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
            </svg>
            {{ remoteState.paused ? t('resume') : t('pause') }}
          </button>

          <button class="btn btn-secondary" :title="t('nextMedia')" @click="sendRemoteCommand('next')">
            {{ t('next') }}
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m9 18 6-6-6-6" />
            </svg>
          </button>

          <button class="icon-btn icon-btn-outline" :title="t('counterclockwise90')" :aria-label="t('rotateLeft90')" @click="sendRemoteCommand('rotateLeft')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
            </svg>
          </button>

          <button class="icon-btn icon-btn-outline" :title="t('clockwiseRotate90')" :aria-label="t('rotateRight90')" @click="sendRemoteCommand('rotateRight')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M21 12a9 9 0 1 1-3-6.7L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>

          <button class="btn btn-danger" :title="t('endRemotePlayback')" @click="sendRemoteCommand('exit')">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M10 17l5-5-5-5m5 5H3M14 4h6a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-6" />
            </svg>
            {{ t('stopPlayback') }}
          </button>
        </div>
      </div>
    </section>

    <div class="toast-stack" :class="{ 'with-remote-dock': remoteState.active && remoteState.remote }" aria-live="polite">
      <div v-if="errorMessage" class="toast toast-error">
        <span>{{ errorMessage }}</span>
        <button class="toast-close" :aria-label="t('dismissNotice')" @click="clearNotice">×</button>
      </div>
      <div v-if="successMessage" class="toast toast-success">
        <span>{{ successMessage }}</span>
        <button class="toast-close" :aria-label="t('dismissNotice')" @click="clearNotice">×</button>
      </div>
    </div>

    <div v-if="pendingDeleteItem" class="modal-overlay" @click.self="pendingDeleteItem = null">
      <div class="confirm-dialog" role="dialog" aria-modal="true" aria-labelledby="confirm-title">
        <h3 id="confirm-title">{{ t('removeTitle') }}</h3>
        <p>{{ t('removeQuestion', { name: pendingDeleteItem.name }) }}</p>
        <div class="confirm-actions">
          <button class="btn btn-secondary" @click="pendingDeleteItem = null">{{ t('cancel') }}</button>
          <button class="btn btn-danger" @click="confirmRemoveItem">{{ t('confirmRemove') }}</button>
        </div>
      </div>
    </div>

    <div v-if="previewItem" class="modal-overlay" @click.self="closePreview">
      <div class="preview-window" role="dialog" aria-modal="true">
        <header class="preview-header">
          <div class="preview-title">
            <strong>{{ previewItem.name }}</strong>
            <span>{{ previewItem.mediaType === 'image' ? t('imagePreview') : previewItem.mediaType === 'text' ? t('textPreview') : t('pdfPreview') }}</span>
          </div>
          <button class="icon-btn" :aria-label="t('closePreview')" :title="t('close') + ' (Esc)'" @click="closePreview">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M18 6 6 18M6 6l12 12" />
            </svg>
          </button>
        </header>
        <div ref="previewContent" class="preview-content">
          <div v-if="previewLoading" class="preview-loading">{{ t('renderingPreview') }}</div>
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
          <button class="btn btn-secondary" :disabled="previewLoading" :title="t('counterclockwise90')" @click="rotatePreview(-90)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
            </svg>
            {{ t('rotateLeft') }}
          </button>
          <button
            v-if="previewItem.mediaType !== 'image'"
            class="btn btn-secondary"
            :disabled="previewPage <= 1 || previewLoading"
            :title="t('previous') + ' (←)'"
            @click="changePreviewPage(-1)"
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m15 18-6-6 6-6" />
            </svg>
            {{ t('previous') }}
          </button>
          <span class="preview-page-info">
            {{ previewItem.mediaType === 'image' ? t('image') : t('pagePosition', { current: previewPage, total: previewTotalPages }) }} · {{ previewRotation }}°
          </span>
          <button
            v-if="previewItem.mediaType !== 'image'"
            class="btn btn-secondary"
            :disabled="previewPage >= previewTotalPages || previewLoading"
            :title="t('next') + ' (→)'"
            @click="changePreviewPage(1)"
          >
            {{ t('next') }}
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m9 18 6-6-6-6" />
            </svg>
          </button>
          <button class="btn btn-secondary" :disabled="previewLoading" :title="t('clockwiseRotate90') + ' (R)'" @click="rotatePreview(90)">
            {{ t('rotateRight') }}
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
