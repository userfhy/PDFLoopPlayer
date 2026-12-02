<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { PlaybackFileFitModeChanged } from '../bindings/events'
import type { PDFItem, PlaybackBookmark } from '../bindings/github.com/userfhy/PDFLoopPlayer/models'
import {
  ClosePlaybackWindow,
  GetPDFData,
  GetPlaybackBookmark,
  GetPlaybackSettings,
  GetTheme,
  ListPDFs,
  FinishPlaybackVisit,
  ReportPlaybackState,
  SetFileFitMode,
  SetPlaybackFitMode
} from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'
import {
  base64ToBytes,
  base64ToObjectUrl,
  computeImageStyle,
  fitModeOptions,
  isFitMode,
  mimeTypeForFilename,
  resolveFitMode,
  type FitMode,
  type PlaybackCommand
} from './media'
import { language, t } from './i18n'
import { withPlaybackTimeout } from './playbackTimeout'

import { loadPagedDocument, renderPagedPage, showPageFrame, type PagedDocument, type PagedDocumentTask } from './pagedMedia'


type PlayMode = 'sequential' | 'random'
type RepeatMode = 'loop' | 'once'

const query = new URLSearchParams(window.location.search)
const isRemoteMode = query.get('remote') === '1'
const session = query.get('session') ?? ''
const resumeFromBookmark = query.get('resume') === '1'
let reportSequence = 0
let frameReady = false
let unsubscribeTheme: (() => void) | null = null

function applyTheme(value: unknown) {
  const theme = value === 'dark' ? 'dark' : 'light'
  document.documentElement.dataset.theme = theme
}

const rawPlaylist = ref<PDFItem[]>([])
const playlist = ref<PDFItem[]>([])
const playMode = ref<PlayMode>('sequential')
const repeatMode = ref<RepeatMode>('loop')
const itemIndex = ref(0)
const pageNumber = ref(1)
const totalPages = ref(0)
const pagedDocument = shallowRef<PagedDocument | null>(null)
let pagedLoadingTask: PagedDocumentTask | null = null
const playbackStage = ref<HTMLElement | null>(null)
const canvas = ref<HTMLCanvasElement | null>(null)
const imageUrl = ref('')
const displayedMediaType = ref<'page' | 'image'>('page')
const imageNatural = ref<{ width: number; height: number } | null>(null)
const currentRotation = ref(0)
const globalFitMode = ref<FitMode>('fit')
type TransitionEffect = 'none' | 'fade' | 'slide' | 'zoom'
const transitionEffect = ref<TransitionEffect>('fade')
const transitionDuration = ref(500)
const transitionLayers = new Set<HTMLElement>()
const pendingFileModes = ref(new Map<string, { mode: FitMode; token: symbol }>())
let unsubscribeFileFitMode: (() => void) | undefined
let fitModeChanged = false
let fitModeSave = Promise.resolve()
let redrawPending = false
let disposed = false
let playedThroughPage = 0
let resizeTimer: ReturnType<typeof setTimeout> | undefined
const loading = ref(true)
const hasVisibleFrame = ref(false)
let renderSequence = 0
const paused = ref(false)
const playbackError = shallowRef<(() => string) | null>(null)
const fitModeError = ref('')
const playCountError = ref('')
const errorMessage = computed(() => playbackError.value?.() || fitModeError.value || playCountError.value)
const controlsVisible = ref(!isRemoteMode)
const failedIDs = new Set<string>()
const rotations = new Map<string, number>()
let hasLoadedAny = false
let lastLoadedId = ''
let timer: ReturnType<typeof setTimeout> | undefined
let controlsTimer: ReturnType<typeof setTimeout> | undefined
let unsubscribeCommand: (() => void) | null = null
let remainingMs = 0
let totalDurationMs = 0
let deadline = 0

const currentItem = computed(() => playlist.value[itemIndex.value] ?? null)
const fitMode = computed(() => {
  const item = currentItem.value
  const pending = item ? pendingFileModes.value.get(item.id) : undefined
  return resolveFitMode(pending?.mode ?? item?.fitMode, globalFitMode.value)
})
const isCurrentImage = computed(() => currentItem.value?.mediaType === 'image')
const secondsUntilAdvance = ref(0)
const progressPercent = ref(0)
const stageSize = ref({ width: 1, height: 1 })
const fitPadding = isRemoteMode ? 0 : 32
let stageObserver: ResizeObserver | undefined
let countdown: ReturnType<typeof setInterval> | undefined

const imageStyle = computed(() => {
  if (!isCurrentImage.value || !imageNatural.value) return undefined
  const { width, height } = stageSize.value
  return computeImageStyle(
    imageNatural.value.width,
    imageNatural.value.height,
    currentRotation.value,
    width,
    height,
    height,
    fitMode.value,
    fitPadding
  )
})

function syncRemoteState() {
  if (disposed) return
  const item = currentItem.value
  const position: PlaybackBookmark | null = frameReady && item ? {
    itemId: item.id,
    itemName: item.name,
    mediaType: item.mediaType,
    pageNumber: pageNumber.value,
    totalPages: totalPages.value,
    remainingMs: Math.floor(timeLeft()),
    playedThroughPage,
    updatedAt: ''
  } : null
  void ReportPlaybackState(session, ++reportSequence, {
    revision: 0,
    active: true,
    remote: isRemoteMode,
    screenName: '',
    itemName: currentItem.value?.name ?? '',
    itemIndex: playlist.value.length > 0 ? itemIndex.value + 1 : 0,
    totalItems: playlist.value.length,
    pageNumber: pageNumber.value,
    totalPages: totalPages.value,
    mediaType: currentItem.value?.mediaType ?? 'pdf',
    playMode: playMode.value,
    repeatMode: repeatMode.value,
    fitMode: fitMode.value,
    paused: paused.value,
    secondsLeft: secondsUntilAdvance.value,
    progress: progressPercent.value,
    rotation: currentRotation.value,
    errorMessage: errorMessage.value
  }, position).catch(() => {})
}

function revokeImageUrl() {
  if (imageUrl.value) {
    URL.revokeObjectURL(imageUrl.value)
    imageUrl.value = ''
  }
  imageNatural.value = null
}

function clearSchedule() {
  if (timer) clearTimeout(timer)
  if (countdown) clearInterval(countdown)
  timer = undefined
  countdown = undefined
}

function durationForPage(item: PDFItem, pages: number) {
  if (item.mediaType === 'image') {
    return Math.max(1, Number(item.pageDuration)) * 1000
  }
  const seconds = item.timingMode === 'document'
    ? Number(item.totalDuration) / Math.max(pages, 1)
    : Number(item.pageDuration)
  return Math.max(1, seconds) * 1000
}

function timeLeft() {
  return paused.value ? remainingMs : Math.max(0, deadline - Date.now())
}

function updateCountdownState(report = true) {
  const leftMs = timeLeft()
  const nextSeconds = Math.max(0, Math.ceil(leftMs / 1000))
  const nextProgress = totalDurationMs > 0
    ? Math.round((Math.min(totalDurationMs, Math.max(0, totalDurationMs - leftMs)) / totalDurationMs) * 100)
    : 0
  const secondsChanged = nextSeconds !== secondsUntilAdvance.value
  secondsUntilAdvance.value = nextSeconds
  progressPercent.value = nextProgress
  // Keep local animation smooth without repainting the control window five times a second.
  if (report && secondsChanged) syncRemoteState()
}

function scheduleNext(savedRemaining?: number) {
  clearSchedule()
  const item = currentItem.value
  if (disposed || !item || !frameReady) return
  totalDurationMs = durationForPage(item, totalPages.value)
  remainingMs = savedRemaining === undefined ? totalDurationMs : Math.max(0, Math.min(savedRemaining, totalDurationMs))
  deadline = Date.now() + remainingMs
  updateCountdownState(false)
  syncRemoteState()
  if (paused.value) return
  countdown = setInterval(updateCountdownState, 200)
  timer = setTimeout(() => void nextPage(true), remainingMs)
}

function transitionCurrentFrame() {
  const stage = playbackStage.value
  if (!stage || !hasVisibleFrame.value || transitionEffect.value === 'none' || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return

  for (const layer of transitionLayers) layer.remove()
  transitionLayers.clear()

  const current = displayedMediaType.value === 'image'
    ? stage.querySelector<HTMLImageElement>('.playback-image')
    : canvas.value
  if (!current) return
  const style = getComputedStyle(current)
  const sourceWidth = current instanceof HTMLCanvasElement ? current.width : current.naturalWidth
  const sourceHeight = current instanceof HTMLCanvasElement ? current.height : current.naturalHeight
  if (!sourceWidth || !sourceHeight) return
  const pixelRatio = Math.min(window.devicePixelRatio || 1, 2)
  const scale = Math.min(1, stage.clientWidth * pixelRatio / sourceWidth, stage.clientHeight * pixelRatio / sourceHeight)
  const snapshot = document.createElement('canvas')
  snapshot.width = Math.max(1, Math.floor(sourceWidth * scale))
  snapshot.height = Math.max(1, Math.floor(sourceHeight * scale))
  const context = snapshot.getContext('2d')
  if (!context) return
  try {
    context.drawImage(current, 0, 0, snapshot.width, snapshot.height)
  } catch {
    return
  }
  snapshot.style.width = style.width
  snapshot.style.height = style.height
  snapshot.style.transform = style.transform
  snapshot.style.objectFit = style.objectFit
  snapshot.style.gridArea = '1 / 1'

  const layer = document.createElement('div')
  layer.className = 'playback-transition-layer'
  layer.append(snapshot)
  stage.append(layer)
  transitionLayers.add(layer)

  const keyframes: Keyframe[] = transitionEffect.value === 'slide'
    ? [{ transform: 'translateX(0)', opacity: 1 }, { transform: 'translateX(-18%)', opacity: 0 }]
    : transitionEffect.value === 'zoom'
      ? [{ transform: 'scale(1)', opacity: 1 }, { transform: 'scale(0.86)', opacity: 0 }]
      : [{ opacity: 1 }, { opacity: 0 }]
  const animation = layer.animate(keyframes, { duration: transitionDuration.value, easing: 'ease-in-out', fill: 'forwards' })
  void animation.finished.catch(() => {}).finally(() => {
    layer.remove()
    transitionLayers.delete(layer)
  })
}

async function renderPage(animate = false) {
  if (isCurrentImage.value) return false
  const source = pagedDocument.value
  const target = canvas.value
  const targetPageNumber = pageNumber.value
  if (!source || !target || disposed) return false

  const renderId = ++renderSequence
  const { width, height } = stageSize.value
  const frame = await renderPagedPage(source, targetPageNumber, currentRotation.value, fitMode.value, width, height, {
    projection: isRemoteMode,
    padding: fitPadding
  })

  // Keep the last complete frame visible while the next page renders.
  if (renderId !== renderSequence || source !== pagedDocument.value || targetPageNumber !== pageNumber.value || target !== canvas.value) return false
  if (animate) transitionCurrentFrame()
  if (!showPageFrame(target, frame)) return false
  if (targetPageNumber === playedThroughPage + 1) playedThroughPage = targetPageNumber
  displayedMediaType.value = 'page'
  revokeImageUrl()
  hasVisibleFrame.value = true
  return true
}

function buildRoundQueue(source: PDFItem[], avoidFirstId = ''): PDFItem[] {
  const list = [...source]
  if (playMode.value !== 'random') return list
  for (let i = list.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1))
    ;[list[i], list[j]] = [list[j], list[i]]
  }
  if (avoidFirstId && list.length > 1 && list[0].id === avoidFirstId) {
    const swapIndex = 1 + Math.floor(Math.random() * (list.length - 1))
    ;[list[0], list[swapIndex]] = [list[swapIndex], list[0]]
  }
  return list
}

function releasePagedDocument() {
  const task = pagedLoadingTask
  pagedLoadingTask = null
  pagedDocument.value = null
  // Start cleanup without making the next file wait on the previous PDF worker.
  void task?.destroy().catch(() => {})
}

async function tryLoadItemAt(index: number, initialPage: 'first' | 'last', bookmark?: PlaybackBookmark): Promise<boolean> {
  const item = playlist.value[index]
  if (disposed || !item || failedIDs.has(item.id)) return false
  loading.value = true
  frameReady = false
  playedThroughPage = 0
  renderSequence++
  playbackError.value = null
  try {
    releasePagedDocument()
    const read = GetPDFData(item.id)
    const base64 = await withPlaybackTimeout(read, 30000, () => t('playbackLoadTimeout'), () => { void read.cancel().catch(() => {}) })
    if (disposed) return false
    if (!base64) throw new Error(t('emptyFile'))

    if (item.mediaType === 'image') {
      const url = base64ToObjectUrl(base64, mimeTypeForFilename(item.name))
      const img = new Image()
      try {
        const decoded = new Promise<void>((resolve, reject) => {
          img.onload = () => resolve()
          img.onerror = () => reject(new Error(t('invalidImage')))
          img.src = url
        })
        await withPlaybackTimeout(decoded, 30000, () => t('playbackLoadTimeout'))
        if (disposed) return false
        if (hasLoadedAny) transitionCurrentFrame()
        const previousUrl = imageUrl.value
        imageNatural.value = { width: img.naturalWidth, height: img.naturalHeight }
        imageUrl.value = url
        displayedMediaType.value = 'image'
        hasVisibleFrame.value = true
        if (previousUrl) URL.revokeObjectURL(previousUrl)
      } finally {
        img.onload = null
        img.onerror = null
        if (imageUrl.value !== url) URL.revokeObjectURL(url)
      }
      itemIndex.value = index
      totalPages.value = 1
      pageNumber.value = 1
      playedThroughPage = 1
      currentRotation.value = rotations.get(item.id) ?? item.rotation
      hasLoadedAny = true
      lastLoadedId = item.id
      await nextTick()
      frameReady = true
      loading.value = false
      scheduleNext(bookmark?.mediaType === 'image' ? bookmark.remainingMs : undefined)
      return true
    }

    if (disposed) return false
    pagedLoadingTask = loadPagedDocument(base64ToBytes(base64), item.mediaType)
    const source = await withPlaybackTimeout(pagedLoadingTask.promise, 30000, () => t('playbackLoadTimeout'))
    if (disposed) return false
    const savedPage = bookmark?.mediaType === item.mediaType ? bookmark : undefined
    if (source.kind === 'text' && savedPage && savedPage.pageNumber > source.numPages) {
      throw new Error(t('textResumePageMissing'))
    }
    itemIndex.value = index
    pagedDocument.value = source
    totalPages.value = source.numPages
    const samePageCount = savedPage?.totalPages === source.numPages
    pageNumber.value = savedPage
      ? Math.min(source.numPages, Math.max(1, savedPage.pageNumber))
      : initialPage === 'last' ? source.numPages : 1
    if (samePageCount && savedPage) playedThroughPage = savedPage.playedThroughPage
    currentRotation.value = rotations.get(item.id) ?? item.rotation
    await nextTick()
    if (!(await renderPage(hasLoadedAny))) throw new Error(t('pageRenderFailed'))
    hasLoadedAny = true
    lastLoadedId = item.id
    frameReady = true
    loading.value = false
    scheduleNext(samePageCount ? savedPage?.remainingMs : undefined)
    return true
  } catch (error) {
    if (disposed) return false
    releasePagedDocument()
    failedIDs.add(item.id)
    const detail = error instanceof Error ? error.message : String(error)
    playbackError.value = () => t(bookmark ? 'resumeFileFailed' : 'skippedFile', { name: item.name, error: detail })
    syncRemoteState()
    return false
  }
}

async function finishOrLoop(): Promise<boolean> {
  if (repeatMode.value === 'once') {
    loading.value = false
    clearSchedule()
    if (hasLoadedAny) {
      void ClosePlaybackWindow().catch(() => {})
      return true
    }
    playbackError.value ??= () => t('noPlayableFiles')
    syncRemoteState()
    return false
  }

  if (failedIDs.size >= rawPlaylist.value.length) {
    loading.value = false
    clearSchedule()
    playbackError.value ??= () => t('noPlayableFiles')
    syncRemoteState()
    return false
  }

  playlist.value = buildRoundQueue(rawPlaylist.value, lastLoadedId)
  for (let i = 0; i < playlist.value.length; i++) {
    if (await tryLoadItemAt(i, 'first')) return true
  }
  loading.value = false
  clearSchedule()
  playbackError.value ??= () => t('noPlayableFiles')
  syncRemoteState()
  return false
}

async function loadForward(startIndex: number): Promise<boolean> {
  for (let i = startIndex; i < playlist.value.length; i++) {
    if (await tryLoadItemAt(i, 'first')) return true
  }
  return disposed ? false : finishOrLoop()
}

async function loadBackward(startIndex: number): Promise<boolean> {
  for (let i = startIndex; i >= 0; i--) {
    if (await tryLoadItemAt(i, 'last')) return true
  }
  if (repeatMode.value === 'once') {
    loading.value = false
    scheduleNext()
    return false
  }
  for (let i = playlist.value.length - 1; i > startIndex; i--) {
    if (await tryLoadItemAt(i, 'last')) return true
  }
  loading.value = false
  clearSchedule()
  return false
}

async function turnPage(page: number) {
  const previousPage = pageNumber.value
  pageNumber.value = page
  try {
    if (!(await renderPage(true))) throw new Error(t('pageRenderFailed'))
    frameReady = true
    playbackError.value = null
    loading.value = false
    scheduleNext()
  } catch (error) {
    if (disposed) return
    // The canvas still shows the old page. Keep its saved position and allow retry.
    pageNumber.value = previousPage
    frameReady = true
    remainingMs = timeLeft()
    paused.value = true
    updateCountdownState(false)
    playbackError.value = () => error instanceof Error ? error.message : String(error)
    loading.value = false
    syncRemoteState()
  }
}

async function nextPage(automatic = false) {
  const item = currentItem.value
  if (!item || loading.value || !frameReady) return
  clearSchedule()
  loading.value = true
  frameReady = false
  if (pageNumber.value < totalPages.value) {
    await turnPage(pageNumber.value + 1)
    return
  }
  // Retire an elapsed visit; only count it if every page was displayed.
  if (automatic) {
    try {
      await FinishPlaybackVisit(session, ++reportSequence, item.id, playedThroughPage === totalPages.value)
      playCountError.value = ''
    } catch (error) {
      playCountError.value = error instanceof Error ? error.message : String(error)
    }
    if (disposed) return
  }
  await loadForward(itemIndex.value + 1)
}

async function previousPage() {
  if (loading.value || !currentItem.value || !frameReady) return
  if (pageNumber.value === 1 && itemIndex.value === 0 && repeatMode.value === 'once') return
  clearSchedule()
  loading.value = true
  frameReady = false
  if (pageNumber.value > 1) {
    await turnPage(pageNumber.value - 1)
    return
  }
  const previousIndex = itemIndex.value > 0 ? itemIndex.value - 1 : playlist.value.length - 1
  await loadBackward(previousIndex)
}

function togglePause() {
  if (loading.value || !frameReady) return
  if (!paused.value) {
    remainingMs = timeLeft()
    paused.value = true
    clearSchedule()
    updateCountdownState(false)
    syncRemoteState()
  } else {
    paused.value = false
    scheduleNext(remainingMs)
  }
}

function requestRedraw() {
  if (loading.value) {
    redrawPending = true
    return
  }
  void renderPage().catch(error => {
    if (disposed || loading.value) return
    playbackError.value = () => error instanceof Error ? error.message : String(error)
    syncRemoteState()
  })
}

function changeFitMode(mode: unknown) {
  if (!isFitMode(mode)) return
  const item = currentItem.value
  const file = item && isFitMode(item.fitMode) ? item : undefined
  const pending = { mode, token: Symbol() }
  if (file) pendingFileModes.value.set(file.id, pending)
  else {
    fitModeChanged = true
    globalFitMode.value = mode
  }

  // Serialize writes so fast toggles cannot persist out of order.
  fitModeSave = fitModeSave.then(async () => {
    try {
      if (file) {
        await SetFileFitMode(file.id, mode)
        file.fitMode = mode
      } else {
        await SetPlaybackFitMode(mode)
      }
      fitModeError.value = ''
    } catch (error) {
      fitModeError.value = error instanceof Error ? error.message : String(error)
    } finally {
      if (file && pendingFileModes.value.get(file.id)?.token === pending.token) pendingFileModes.value.delete(file.id)
      if (!disposed) syncRemoteState()
    }
  })
}

function rotate(direction: number) {
  if (loading.value || !frameReady || !currentItem.value) return
  currentRotation.value = (currentRotation.value + direction + 360) % 360
  rotations.set(currentItem.value.id, currentRotation.value)
  requestRedraw()
}

function measureStage() {
  const stage = playbackStage.value
  if (!stage || !stage.clientWidth || !stage.clientHeight) return false
  const { clientWidth: width, clientHeight: height } = stage
  if (width === stageSize.value.width && height === stageSize.value.height) return false
  stageSize.value = { width, height }
  return true
}

function onStageResize() {
  if (!measureStage()) return
  if (resizeTimer) clearTimeout(resizeTimer)
  resizeTimer = setTimeout(requestRedraw, 120)
}

function showControls() {
  if (isRemoteMode) return
  controlsVisible.value = true
  if (controlsTimer) clearTimeout(controlsTimer)
  controlsTimer = setTimeout(() => {
    controlsVisible.value = false
  }, 3500)
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') void ClosePlaybackWindow()
  else if (event.key === 'ArrowRight' || event.key === 'PageDown') void nextPage()
  else if (event.key === 'ArrowLeft' || event.key === 'PageUp') void previousPage()
  else if (event.code === 'Space') {
    event.preventDefault()
    togglePause()
  } else if (event.key.toLowerCase() === 'r') void rotate(90)
}

function handleRemoteCommand(command: PlaybackCommand | null | undefined) {
  if (!command) return
  switch (command.action) {
    case 'prev':
      void previousPage()
      break
    case 'next':
      void nextPage()
      break
    case 'togglePause':
      togglePause()
      break
    case 'rotateLeft':
      void rotate(-90)
      break
    case 'rotateRight':
      void rotate(90)
      break
    case 'fitMode':
      changeFitMode(command.value)
      break
    case 'exit':
      void ClosePlaybackWindow()
      break
  }
}

watch(language, () => {
  if (errorMessage.value) syncRemoteState()
})

watch([() => currentItem.value?.id, fitMode], ([id, mode], [previousID, previousMode]) => {
  if (id !== previousID || mode === previousMode) return
  measureStage()
  requestRedraw()
  if (!disposed) syncRemoteState()
}, { flush: 'post' })
watch(loading, busy => {
  if (busy || !redrawPending) return
  redrawPending = false
  requestRedraw()
})

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('mousemove', showControls)
  measureStage()
  if (playbackStage.value) {
    stageObserver = new ResizeObserver(onStageResize)
    stageObserver.observe(playbackStage.value)
  }
  unsubscribeCommand = Events.On('playback:command', ev => {
    handleRemoteCommand(ev.data as PlaybackCommand)
  })
  unsubscribeFileFitMode = Events.On(PlaybackFileFitModeChanged, ({ data }) => {
    const item = rawPlaylist.value.find(entry => entry.id === data.id)
    if (item) item.fitMode = data.fitMode
  })
  let receivedThemeChange = false
  unsubscribeTheme = Events.On('theme:changed', ev => {
    receivedThemeChange = true
    applyTheme(ev.data)
  })
  void GetTheme().then(theme => {
    if (!receivedThemeChange) applyTheme(theme)
  }).catch(() => {})
  try {
    const [items, settings, bookmark] = await withPlaybackTimeout(Promise.all([
      ListPDFs(),
      GetPlaybackSettings(),
      resumeFromBookmark ? GetPlaybackBookmark() : null
    ]), 30000, () => t('playbackLoadTimeout'))
    if (disposed) return
    playMode.value = settings?.playMode === 'random' ? 'random' : 'sequential'
    repeatMode.value = settings?.repeatMode === 'once' ? 'once' : 'loop'
    if (!fitModeChanged && isFitMode(settings?.fitMode)) globalFitMode.value = settings.fitMode
    if (settings?.transition === 'none' || settings?.transition === 'fade' || settings?.transition === 'slide' || settings?.transition === 'zoom') transitionEffect.value = settings.transition
    if ([300, 500, 800].includes(settings?.transitionDuration ?? 0)) transitionDuration.value = settings!.transitionDuration
    rawPlaylist.value = (items ?? []).filter(item => item.enabled)
    playlist.value = buildRoundQueue(rawPlaylist.value)
    if (resumeFromBookmark) {
      const index = playlist.value.findIndex(item => item.id === bookmark?.itemId)
      if (!bookmark || index < 0) throw new Error(t('resumeUnavailable'))
      if (playMode.value === 'random' && index > 0) {
        const [item] = playlist.value.splice(index, 1)
        playlist.value.unshift(item)
      }
      if (!(await tryLoadItemAt(playMode.value === 'random' ? 0 : index, 'first', bookmark))) {
        loading.value = false
        syncRemoteState()
      }
      return
    }
    if (!rawPlaylist.value.length) {
      playbackError.value = () => t('noEnabledFiles')
      loading.value = false
      syncRemoteState()
      return
    }
    await loadForward(0)
  } catch (error) {
    playbackError.value = () => error instanceof Error ? error.message : String(error)
    loading.value = false
    syncRemoteState()
  }
})

onBeforeUnmount(() => {
  disposed = true
  renderSequence++
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('mousemove', showControls)
  stageObserver?.disconnect()
  unsubscribeCommand?.()
  unsubscribeCommand = null
  unsubscribeTheme?.()
  unsubscribeFileFitMode?.()
  unsubscribeTheme = null
  if (resizeTimer) clearTimeout(resizeTimer)
  for (const layer of transitionLayers) layer.remove()
  transitionLayers.clear()
  clearSchedule()
  if (controlsTimer) clearTimeout(controlsTimer)
  revokeImageUrl()
  releasePagedDocument()
})
</script>

<template>
  <main
    class="playback-view"
    :class="{ 'playback-cursor-hidden': isRemoteMode || !controlsVisible }"
    @mousemove="showControls"
  >
    <div
      ref="playbackStage"
      class="playback-stage"
      :class="{ 'playback-stage-safe': !isRemoteMode && controlsVisible && (fitMode === 'fit' || fitMode === 'height') }"
    >
      <img
        v-if="displayedMediaType === 'image' && imageUrl"
        :src="imageUrl"
        :alt="currentItem?.name ?? t('imagePlayback')"
        class="playback-image"
        :style="imageStyle"
      />
      <canvas v-show="displayedMediaType === 'page'" ref="canvas" class="playback-canvas"></canvas>
      <div v-if="loading && !hasVisibleFrame" class="playback-loading">{{ t('loadingPlayback') }}</div>
      <div v-if="errorMessage" class="playback-error">{{ errorMessage }}</div>
    </div>

    <transition name="controls-fade">
      <nav v-if="!isRemoteMode && controlsVisible" class="playback-pill" :aria-label="t('playbackControls')">
        <div class="playback-progress-track">
          <div class="playback-progress-bar" :style="{ width: `${progressPercent}%` }"></div>
        </div>

        <div class="playback-current">
          <strong :title="currentItem?.name">{{ currentItem?.name ?? 'PDFLoopPlayer' }}</strong>
          <div class="playback-meta">
            <span>
              {{
                currentItem
                  ? [
                      t('filePosition', { current: itemIndex + 1, total: playlist.length }),
                      isCurrentImage ? t('image') : t('pagePosition', { current: pageNumber, total: totalPages }),
                      t(playMode === 'random' ? 'random' : 'sequential'),
                      t(repeatMode === 'once' ? 'once' : 'loop')
                    ].join(' · ')
                  : errorMessage
              }}
            </span>
            <span v-if="currentItem" class="playback-countdown-pill">
              {{ paused ? t('paused') : t('countdown', { seconds: secondsUntilAdvance }) }}
            </span>
          </div>
        </div>

        <div class="playback-buttons">
          <label class="fit-mode-control">
            <span>{{ t('display') }}</span>
            <select :value="fitMode" :aria-label="t('fitMode')" @change="changeFitMode(($event.target as HTMLSelectElement).value)">
              <option v-for="option in fitModeOptions" :key="option.value" :value="option.value">{{ t(option.label) }}</option>
            </select>
          </label>

          <button :title="t('previousMedia') + ' (�?/ PageUp)'" @click="previousPage">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m15 18-6-6 6-6" />
            </svg>
            {{ t('previous') }}
          </button>

          <button class="playback-primary" :title="t('pauseResume') + ' (Space)'" @click="togglePause">
            <svg v-if="paused" viewBox="0 0 24 24" aria-hidden="true">
              <polygon points="7 5 19 12 7 19 7 5" fill="currentColor" stroke="none" />
            </svg>
            <svg v-else viewBox="0 0 24 24" aria-hidden="true">
              <rect x="6" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
              <rect x="14" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
            </svg>
            {{ paused ? t('resume') : t('pause') }}
          </button>

          <button :title="t('nextMedia') + ' (�?/ PageDown)'" @click="nextPage()">
            {{ t('next') }}
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m9 18 6-6-6-6" />
            </svg>
          </button>

          <button :title="t('counterclockwise90')" :aria-label="t('rotateLeft90')" @click="rotate(-90)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
            </svg>
          </button>

          <button :title="t('clockwiseRotate90') + ' (R)'" :aria-label="t('rotateRight90')" @click="rotate(90)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M21 12a9 9 0 1 1-3-6.7L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>

          <button type="button" class="playback-exit" :title="t('exitPlayback') + ' (Esc)'" @click="ClosePlaybackWindow">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M10 17l5-5-5-5m5 5H3M14 4h6a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-6" />
            </svg>
            {{ t('exitPlayback') }}
          </button>
        </div>
      </nav>
    </transition>
  </main>
</template>
