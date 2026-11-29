<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import { Events } from '@wailsio/runtime'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import type { PDFItem } from '../bindings/github.com/userfhy/PDFLoopPlayer/models'
import {
  ClosePlaybackWindow,
  GetPDFData,
  GetPlaybackSettings,
  ListPDFs,
  ReportPlaybackState
} from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'
import {
  base64ToBytes,
  base64ToObjectUrl,
  computeImageStyle,
  mimeTypeForFilename,
  type FitMode,
  type PlaybackCommand
} from './media'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc

type PlayMode = 'sequential' | 'random'
type RepeatMode = 'loop' | 'once'

const isRemoteMode = new URLSearchParams(window.location.search).get('remote') === '1'

const rawPlaylist = ref<PDFItem[]>([])
const playlist = ref<PDFItem[]>([])
const playMode = ref<PlayMode>('sequential')
const repeatMode = ref<RepeatMode>('loop')
const itemIndex = ref(0)
const pageNumber = ref(1)
const totalPages = ref(0)
const pdfDocument = shallowRef<pdfjsLib.PDFDocumentProxy | null>(null)
let pdfLoadingTask: pdfjsLib.PDFDocumentLoadingTask | null = null
const canvas = ref<HTMLCanvasElement | null>(null)
const imageUrl = ref('')
const imageNatural = ref<{ width: number; height: number } | null>(null)
const currentRotation = ref(0)
const fitMode = ref<FitMode>('fit')
let resizeTimer: ReturnType<typeof setTimeout> | undefined
const loading = ref(true)
const paused = ref(false)
const errorMessage = ref('')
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
const isCurrentImage = computed(() => currentItem.value?.mediaType === 'image')
const secondsUntilAdvance = ref(0)
const progressPercent = ref(0)
const viewportSize = ref({ width: window.innerWidth, height: window.innerHeight })
let countdown: ReturnType<typeof setInterval> | undefined

const imageStyle = computed(() => {
  if (!isCurrentImage.value || !imageNatural.value) return undefined
  const viewportWidth = viewportSize.value.width
  const viewportHeight = viewportSize.value.height
  const toolbarShown = !isRemoteMode && controlsVisible.value
  const safeHeight = toolbarShown ? Math.max(1, viewportHeight - 92) : viewportHeight
  return computeImageStyle(
    imageNatural.value.width,
    imageNatural.value.height,
    currentRotation.value,
    viewportWidth,
    viewportHeight,
    safeHeight,
    fitMode.value,
    32
  )
})

function syncRemoteState() {
  void ReportPlaybackState({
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
  })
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

function updateCountdownState() {
  const leftMs = paused.value ? remainingMs : Math.max(0, deadline - Date.now())
  const nextSeconds = Math.max(0, Math.ceil(leftMs / 1000))
  const nextProgress = totalDurationMs > 0
    ? Math.round((Math.min(totalDurationMs, Math.max(0, totalDurationMs - leftMs)) / totalDurationMs) * 100)
    : 0
  const changed = nextSeconds !== secondsUntilAdvance.value || nextProgress !== progressPercent.value
  secondsUntilAdvance.value = nextSeconds
  progressPercent.value = nextProgress
  if (changed) syncRemoteState()
}

function scheduleNext(duration = durationForPage(currentItem.value!, totalPages.value), resetTotal = true) {
  clearSchedule()
  if (paused.value || !currentItem.value) return
  if (resetTotal || totalDurationMs <= 0) {
    totalDurationMs = duration
  }
  remainingMs = duration
  deadline = Date.now() + duration
  updateCountdownState()
  syncRemoteState()
  countdown = setInterval(updateCountdownState, 200)
  timer = setTimeout(() => void nextPage(), duration)
}

async function renderPage() {
  if (isCurrentImage.value) {
    syncRemoteState()
    return
  }
  const pdf = pdfDocument.value
  const target = canvas.value
  if (!pdf || !target) return
  const page = await pdf.getPage(pageNumber.value)
  const rotation = (page.rotate + currentRotation.value) % 360
  const base = page.getViewport({ scale: 1, rotation })
  const viewportWidth = window.innerWidth
  const viewportHeight = window.innerHeight
  const toolbarShown = !isRemoteMode && controlsVisible.value
  const safeHeight = toolbarShown ? Math.max(1, viewportHeight - 92) : viewportHeight
  const widthScale = viewportWidth / base.width
  const heightScale = viewportHeight / base.height
  let scale: number
  let cssWidth: number
  let cssHeight: number

  switch (fitMode.value) {
    case 'fill':
      scale = Math.max(widthScale, heightScale)
      cssWidth = base.width * scale
      cssHeight = base.height * scale
      break
    case 'stretch':
      scale = Math.min(Math.max(widthScale, heightScale), 3)
      cssWidth = viewportWidth
      cssHeight = viewportHeight
      break
    case 'width':
      scale = widthScale
      cssWidth = viewportWidth
      cssHeight = base.height * scale
      break
    case 'height':
      scale = safeHeight / base.height
      cssWidth = base.width * scale
      cssHeight = safeHeight
      break
    default:
      scale = Math.min((viewportWidth - 32) / base.width, (safeHeight - 32) / base.height)
      cssWidth = base.width * scale
      cssHeight = base.height * scale
  }

  const viewport = page.getViewport({ scale, rotation })
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  target.width = Math.max(1, Math.floor(viewport.width * dpr))
  target.height = Math.max(1, Math.floor(viewport.height * dpr))
  target.style.width = `${Math.floor(cssWidth)}px`
  target.style.height = `${Math.floor(cssHeight)}px`
  const context = target.getContext('2d')
  if (!context) return
  await page.render({
    canvas: target,
    canvasContext: context,
    viewport,
    transform: dpr === 1 ? undefined : [dpr, 0, 0, dpr, 0, 0]
  }).promise
  syncRemoteState()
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

async function tryLoadItemAt(index: number, initialPage: 'first' | 'last'): Promise<boolean> {
  const item = playlist.value[index]
  if (!item || failedIDs.has(item.id)) return false
  loading.value = true
  errorMessage.value = ''
  try {
    await pdfLoadingTask?.destroy()
    pdfLoadingTask = null
    pdfDocument.value = null
    revokeImageUrl()

    const base64 = await GetPDFData(item.id)
    if (!base64) throw new Error('文件内容为空')

    if (item.mediaType === 'image') {
      const url = base64ToObjectUrl(base64, mimeTypeForFilename(item.name))
      await new Promise<void>((resolve, reject) => {
        const img = new Image()
        img.onload = () => {
          imageNatural.value = { width: img.naturalWidth, height: img.naturalHeight }
          imageUrl.value = url
          resolve()
        }
        img.onerror = () => {
          URL.revokeObjectURL(url)
          reject(new Error('无法解码图片文件'))
        }
        img.src = url
      })
      itemIndex.value = index
      totalPages.value = 1
      pageNumber.value = 1
      currentRotation.value = rotations.get(item.id) ?? item.rotation
      hasLoadedAny = true
      lastLoadedId = item.id
      await nextTick()
      loading.value = false
      scheduleNext()
      return true
    }

    const bytes = base64ToBytes(base64)
    pdfLoadingTask = pdfjsLib.getDocument({ data: bytes })
    const pdf = await pdfLoadingTask.promise
    itemIndex.value = index
    pdfDocument.value = pdf
    totalPages.value = pdf.numPages
    pageNumber.value = initialPage === 'last' ? pdf.numPages : 1
    currentRotation.value = rotations.get(item.id) ?? item.rotation
    hasLoadedAny = true
    lastLoadedId = item.id
    await nextTick()
    await renderPage()
    loading.value = false
    scheduleNext()
    return true
  } catch (error) {
    failedIDs.add(item.id)
    errorMessage.value = `跳过无法读取的文件：${item.name}（${error instanceof Error ? error.message : String(error)}）`
    syncRemoteState()
    return false
  }
}

async function finishOrLoop(): Promise<boolean> {
  if (repeatMode.value === 'once') {
    loading.value = false
    clearSchedule()
    if (hasLoadedAny) {
      ClosePlaybackWindow()
      return true
    }
    errorMessage.value = '没有可播放的 PDF 或图片文件。'
    syncRemoteState()
    return false
  }

  if (failedIDs.size >= rawPlaylist.value.length) {
    loading.value = false
    clearSchedule()
    errorMessage.value = '没有可播放的 PDF 或图片文件。'
    syncRemoteState()
    return false
  }

  playlist.value = buildRoundQueue(rawPlaylist.value, lastLoadedId)
  for (let i = 0; i < playlist.value.length; i++) {
    if (await tryLoadItemAt(i, 'first')) return true
  }
  loading.value = false
  clearSchedule()
  errorMessage.value = '没有可播放的 PDF 或图片文件。'
  syncRemoteState()
  return false
}

async function loadForward(startIndex: number): Promise<boolean> {
  for (let i = startIndex; i < playlist.value.length; i++) {
    if (await tryLoadItemAt(i, 'first')) return true
  }
  return finishOrLoop()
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

async function nextPage() {
  clearSchedule()
  if (!currentItem.value) return
  loading.value = true
  try {
    if (pageNumber.value < totalPages.value) {
      pageNumber.value++
      await renderPage()
      loading.value = false
      scheduleNext()
      return
    }
    await loadForward(itemIndex.value + 1)
  } catch (error) {
    loading.value = false
    errorMessage.value = error instanceof Error ? error.message : String(error)
    scheduleNext()
  }
}

async function previousPage() {
  clearSchedule()
  if (!currentItem.value) return
  loading.value = true
  try {
    if (pageNumber.value > 1) {
      pageNumber.value--
      await renderPage()
      loading.value = false
      scheduleNext()
      return
    }
    if (itemIndex.value === 0 && repeatMode.value === 'once') {
      loading.value = false
      scheduleNext()
      return
    }
    const previousIndex = itemIndex.value > 0 ? itemIndex.value - 1 : playlist.value.length - 1
    await loadBackward(previousIndex)
  } catch (error) {
    loading.value = false
    errorMessage.value = error instanceof Error ? error.message : String(error)
    syncRemoteState()
  }
}

function togglePause() {
  if (!currentItem.value) return
  if (!paused.value) {
    remainingMs = Math.max(0, deadline - Date.now())
    paused.value = true
    clearSchedule()
    updateCountdownState()
    syncRemoteState()
  } else {
    paused.value = false
    scheduleNext(remainingMs || 1000, false)
  }
}

async function rotate(direction: number) {
  if (!currentItem.value) return
  currentRotation.value = (currentRotation.value + direction + 360) % 360
  rotations.set(currentItem.value.id, currentRotation.value)
  if (isCurrentImage.value) {
    syncRemoteState()
    return
  }
  loading.value = true
  try {
    await renderPage()
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : String(error)
    syncRemoteState()
  } finally {
    loading.value = false
  }
}

function onResize() {
  viewportSize.value = { width: window.innerWidth, height: window.innerHeight }
  if (resizeTimer) clearTimeout(resizeTimer)
  resizeTimer = setTimeout(() => {
    void renderPage()
  }, 120)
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
      if (['fit', 'fill', 'stretch', 'width', 'height'].includes(command.value)) {
        fitMode.value = command.value as FitMode
        void renderPage()
      }
      break
    case 'exit':
      void ClosePlaybackWindow()
      break
  }
}

watch(controlsVisible, () => {
  void renderPage()
})

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('mousemove', showControls)
  window.addEventListener('resize', onResize)
  unsubscribeCommand = Events.On('playback:command', ev => {
    handleRemoteCommand(ev.data as PlaybackCommand)
  })
  try {
    const [items, settings] = await Promise.all([
      ListPDFs(),
      GetPlaybackSettings()
    ])
    playMode.value = settings?.playMode === 'random' ? 'random' : 'sequential'
    repeatMode.value = settings?.repeatMode === 'once' ? 'once' : 'loop'
    rawPlaylist.value = (items ?? []).filter(item => item.enabled)
    if (!rawPlaylist.value.length) {
      errorMessage.value = '播放列表中没有启用的文件。请返回主窗口启用文件。'
      loading.value = false
      syncRemoteState()
      return
    }
    playlist.value = buildRoundQueue(rawPlaylist.value)
    await loadForward(0)
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : String(error)
    loading.value = false
    syncRemoteState()
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('mousemove', showControls)
  window.removeEventListener('resize', onResize)
  unsubscribeCommand?.()
  unsubscribeCommand = null
  if (resizeTimer) clearTimeout(resizeTimer)
  clearSchedule()
  if (controlsTimer) clearTimeout(controlsTimer)
  revokeImageUrl()
  void pdfLoadingTask?.destroy()
  pdfLoadingTask = null
})
</script>

<template>
  <main
    class="playback-view"
    :class="{ 'playback-cursor-hidden': isRemoteMode || !controlsVisible }"
    @mousemove="showControls"
  >
    <div
      class="playback-stage"
      :class="{ 'playback-stage-safe': !isRemoteMode && controlsVisible && (fitMode === 'fit' || fitMode === 'height') }"
    >
      <img
        v-if="isCurrentImage && imageUrl"
        :src="imageUrl"
        :alt="currentItem?.name ?? '图片播放'"
        class="playback-image"
        :style="imageStyle"
      />
      <canvas v-else ref="canvas" class="playback-canvas"></canvas>
      <div v-if="loading" class="playback-loading">正在加载 / 渲染…</div>
      <div v-if="errorMessage" class="playback-error">{{ errorMessage }}</div>
    </div>

    <transition name="controls-fade">
      <nav v-if="!isRemoteMode && controlsVisible" class="playback-pill" aria-label="播放控制">
        <div class="playback-progress-track">
          <div class="playback-progress-bar" :style="{ width: `${progressPercent}%` }"></div>
        </div>

        <div class="playback-current">
          <strong :title="currentItem?.name">{{ currentItem?.name ?? 'PDFLoopPlayer' }}</strong>
          <div class="playback-meta">
            <span>
              {{
                currentItem
                  ? `文件 ${itemIndex + 1}/${playlist.length} · ${isCurrentImage ? '图片' : `第 ${pageNumber} / ${totalPages} 页`} · ${playMode === 'random' ? '随机' : '顺序'} · ${repeatMode === 'once' ? '单次' : '循环'}`
                  : errorMessage
              }}
            </span>
            <span v-if="currentItem" class="playback-countdown-pill">
              {{ paused ? '已暂停' : `${secondsUntilAdvance}s 后切换` }}
            </span>
          </div>
        </div>

        <div class="playback-buttons">
          <label class="fit-mode-control">
            <span>显示</span>
            <select v-model="fitMode" aria-label="页面显示模式" @change="renderPage">
              <option value="fit">自适应（完整）</option>
              <option value="fill">铺满全屏</option>
              <option value="stretch">拉伸铺满</option>
              <option value="width">适应宽度</option>
              <option value="height">适应高度</option>
            </select>
          </label>

          <button title="上一页 / 上一张 (← / PageUp)" @click="previousPage">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m15 18-6-6 6-6" />
            </svg>
            上一页
          </button>

          <button class="playback-primary" title="暂停 / 继续 (Space)" @click="togglePause">
            <svg v-if="paused" viewBox="0 0 24 24" aria-hidden="true">
              <polygon points="7 5 19 12 7 19 7 5" fill="currentColor" stroke="none" />
            </svg>
            <svg v-else viewBox="0 0 24 24" aria-hidden="true">
              <rect x="6" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
              <rect x="14" y="5" width="4" height="14" rx="1" fill="currentColor" stroke="none" />
            </svg>
            {{ paused ? '继续' : '暂停' }}
          </button>

          <button title="下一页 / 下一张 (→ / PageDown)" @click="nextPage">
            下一页
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="m9 18 6-6-6-6" />
            </svg>
          </button>

          <button title="逆时针旋转 90°" aria-label="左旋转 90°" @click="rotate(-90)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
              <path d="M3 3v5h5" />
            </svg>
          </button>

          <button title="顺时针旋转 90° (R)" aria-label="右旋转 90°" @click="rotate(90)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M21 12a9 9 0 1 1-3-6.7L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>

          <button class="playback-exit" title="退出播放 (Esc)" @click="ClosePlaybackWindow">退出</button>
        </div>
      </nav>
    </transition>
  </main>
</template>
