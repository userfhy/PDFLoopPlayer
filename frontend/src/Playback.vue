<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import type { PDFItem } from '../bindings/github.com/userfhy/PDFLoopPlayer/models'
import { ClosePlaybackWindow, GetPDFData, ListPDFs } from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc

const playlist = ref<PDFItem[]>([])
const itemIndex = ref(0)
const pageNumber = ref(1)
const totalPages = ref(0)
const pdfDocument = shallowRef<pdfjsLib.PDFDocumentProxy | null>(null)
let pdfLoadingTask: pdfjsLib.PDFDocumentLoadingTask | null = null
const canvas = ref<HTMLCanvasElement | null>(null)
const currentRotation = ref(0)
type FitMode = 'fit' | 'fill' | 'stretch' | 'width' | 'height'
const fitMode = ref<FitMode>('fit')
let resizeTimer: ReturnType<typeof setTimeout> | undefined
const loading = ref(true)
const paused = ref(false)
const errorMessage = ref('')
const controlsVisible = ref(true)
const failedIDs = new Set<string>()
const rotations = new Map<string, number>()
let timer: ReturnType<typeof setTimeout> | undefined
let controlsTimer: ReturnType<typeof setTimeout> | undefined
let remainingMs = 0
let totalDurationMs = 0
let deadline = 0

const currentItem = computed(() => playlist.value[itemIndex.value] ?? null)
const secondsUntilAdvance = ref(0)
const progressPercent = ref(0)
let countdown: ReturnType<typeof setInterval> | undefined

function clearSchedule() {
  if (timer) clearTimeout(timer)
  if (countdown) clearInterval(countdown)
  timer = undefined
  countdown = undefined
}

function durationForPage(item: PDFItem, pages: number) {
  const seconds = item.timingMode === 'document'
    ? Number(item.totalDuration) / Math.max(pages, 1)
    : Number(item.pageDuration)
  return Math.max(1, seconds) * 1000
}

function updateCountdownState() {
  const leftMs = paused.value ? remainingMs : Math.max(0, deadline - Date.now())
  secondsUntilAdvance.value = Math.max(0, Math.ceil(leftMs / 1000))
  if (totalDurationMs > 0) {
    const elapsed = Math.min(totalDurationMs, Math.max(0, totalDurationMs - leftMs))
    progressPercent.value = Math.round((elapsed / totalDurationMs) * 100)
  } else {
    progressPercent.value = 0
  }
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
  countdown = setInterval(updateCountdownState, 200)
  timer = setTimeout(() => void nextPage(), duration)
}

async function renderPage() {
  const pdf = pdfDocument.value
  const target = canvas.value
  if (!pdf || !target) return
  const page = await pdf.getPage(pageNumber.value)
  const rotation = (page.rotate + currentRotation.value) % 360
  const base = page.getViewport({ scale: 1, rotation })
  const viewportWidth = window.innerWidth
  const viewportHeight = window.innerHeight
  const safeHeight = Math.max(1, viewportHeight - 92)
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
}

async function loadAt(startIndex: number): Promise<boolean> {
  const length = playlist.value.length
  for (let offset = 0; offset < length; offset++) {
    const index = (startIndex + offset + length) % length
    const item = playlist.value[index]
    if (failedIDs.has(item.id)) continue
    loading.value = true
    errorMessage.value = ''
    try {
      await pdfLoadingTask?.destroy()
      pdfLoadingTask = null
      const base64 = await GetPDFData(item.id)
      if (!base64) throw new Error('PDF 内容为空')
      const binary = atob(base64)
      const bytes = new Uint8Array(binary.length)
      for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
      pdfLoadingTask = pdfjsLib.getDocument({ data: bytes })
      const pdf = await pdfLoadingTask.promise
      itemIndex.value = index
      pdfDocument.value = pdf
      totalPages.value = pdf.numPages
      pageNumber.value = 1
      currentRotation.value = rotations.get(item.id) ?? item.rotation
      await renderPage()
      loading.value = false
      scheduleNext()
      return true
    } catch (error) {
      failedIDs.add(item.id)
      errorMessage.value = `跳过无法读取的文件：${item.name}（${error instanceof Error ? error.message : String(error)}）`
    }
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
    await loadAt(itemIndex.value + 1)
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
    const previousIndex = (itemIndex.value - 1 + playlist.value.length) % playlist.value.length
    const loaded = await loadAt(previousIndex)
    if (loaded) {
      pageNumber.value = totalPages.value
      await renderPage()
      scheduleNext()
    }
  } catch (error) {
    loading.value = false
    errorMessage.value = error instanceof Error ? error.message : String(error)
  }
}

function togglePause() {
  if (!currentItem.value) return
  if (!paused.value) {
    remainingMs = Math.max(0, deadline - Date.now())
    paused.value = true
    clearSchedule()
    updateCountdownState()
  } else {
    paused.value = false
    scheduleNext(remainingMs || 1000, false)
  }
}

async function rotate(direction: number) {
  if (!currentItem.value) return
  currentRotation.value = (currentRotation.value + direction + 360) % 360
  rotations.set(currentItem.value.id, currentRotation.value)
  loading.value = true
  try {
    await renderPage()
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : String(error)
  } finally {
    loading.value = false
  }
}

function onResize() {
  if (resizeTimer) clearTimeout(resizeTimer)
  resizeTimer = setTimeout(() => { void renderPage() }, 120)
}

function showControls() {
  controlsVisible.value = true
  if (controlsTimer) clearTimeout(controlsTimer)
  controlsTimer = setTimeout(() => { controlsVisible.value = false }, 3500)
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

watch(controlsVisible, () => { void renderPage() })

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('mousemove', showControls)
  window.addEventListener('resize', onResize)
  try {
    playlist.value = ((await ListPDFs()) ?? []).filter(item => item.enabled)
    if (!playlist.value.length) {
      errorMessage.value = '播放列表中没有启用的 PDF。请返回主窗口启用文件。'
      loading.value = false
      return
    }
    await loadAt(0)
    if (failedIDs.size === playlist.value.length) {
      errorMessage.value = '没有可播放的 PDF 文件。'
    }
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : String(error)
    loading.value = false
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('mousemove', showControls)
  window.removeEventListener('resize', onResize)
  if (resizeTimer) clearTimeout(resizeTimer)
  clearSchedule()
  if (controlsTimer) clearTimeout(controlsTimer)
  void pdfLoadingTask?.destroy()
  pdfLoadingTask = null
})
</script>

<template>
  <main class="playback-view" :class="{ 'playback-cursor-hidden': !controlsVisible }" @mousemove="showControls">
    <div class="playback-stage" :class="{ 'playback-stage-safe': controlsVisible && (fitMode === 'fit' || fitMode === 'height') }">
      <canvas ref="canvas" class="playback-canvas"></canvas>
      <div v-if="loading" class="playback-loading">正在加载 / 渲染 PDF…</div>
      <div v-if="errorMessage" class="playback-error">{{ errorMessage }}</div>
    </div>

    <transition name="controls-fade">
      <nav v-if="controlsVisible" class="playback-pill" aria-label="播放控制">
        <div class="playback-progress-track">
          <div class="playback-progress-bar" :style="{ width: `${progressPercent}%` }"></div>
        </div>

        <div class="playback-current">
          <strong :title="currentItem?.name">{{ currentItem?.name ?? 'PDFLoopPlayer' }}</strong>
          <div class="playback-meta">
            <span>{{ currentItem ? `第 ${pageNumber} / ${totalPages} 页` : errorMessage }}</span>
            <span v-if="currentItem" class="playback-countdown-pill">
              {{ paused ? '已暂停' : `${secondsUntilAdvance}s 后翻页` }}
            </span>
          </div>
        </div>

        <div class="playback-buttons">
          <label class="fit-mode-control">
            <span>显示</span>
            <select v-model="fitMode" aria-label="PDF 页面显示模式" @change="renderPage">
              <option value="fit">自适应（完整）</option>
              <option value="fill">铺满全屏</option>
              <option value="stretch">拉伸铺满</option>
              <option value="width">适应宽度</option>
              <option value="height">适应高度</option>
            </select>
          </label>

          <button title="上一页 (← / PageUp)" @click="previousPage">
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

          <button title="下一页 (→ / PageDown)" @click="nextPage">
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
