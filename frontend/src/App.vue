<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import type { PDFItem } from '../bindings/github.com/userfhy/PDFLoopPlayer/models'
import {
  DeletePDF,
  GetPDFData,
  ListPDFs,
  ListScreens,
  MovePDF,
  OpenPlaybackWindow,
  PickFolder,
  PickPDFs,
  ScanFolder,
  UpdatePDFSettings
} from '../bindings/github.com/userfhy/PDFLoopPlayer/appservice'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc

const items = ref<PDFItem[]>([])
const loading = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const folderPath = ref('')
const previewItem = ref<PDFItem | null>(null)
const previewPage = ref(1)
const previewTotalPages = ref(0)
const previewCanvas = ref<HTMLCanvasElement | null>(null)
const previewLoading = ref(false)
const previewRotation = ref(0)
const previewPDF = shallowRef<pdfjsLib.PDFDocumentProxy | null>(null)
let previewLoadingTask: pdfjsLib.PDFDocumentLoadingTask | null = null
const filterText = ref('')
const screens = ref<{ id: string; name: string; isPrimary: boolean }[]>([])
const selectedScreenId = ref('')

type Theme = 'dark' | 'light'
const theme = ref<Theme>(localStorage.getItem('pdf-loop-player-theme') === 'dark' ? 'dark' : 'light')
document.documentElement.dataset.theme = theme.value

function toggleTheme() {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
  document.documentElement.dataset.theme = theme.value
  localStorage.setItem('pdf-loop-player-theme', theme.value)
}

const enabledCount = computed(() => items.value.filter(item => item.enabled).length)
const totalSize = computed(() => items.value.reduce((sum, item) => sum + item.fileSize, 0))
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
}

function showError(error: unknown) {
  errorMessage.value = error instanceof Error ? error.message : String(error)
  successMessage.value = ''
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

async function loadItems() {
  loading.value = true
  clearNotice()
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
    items.value = (await PickPDFs()) ?? []
    successMessage.value = 'PDF 已加入播放列表'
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
    items.value = (await PickFolder()) ?? []
    successMessage.value = '目录中的 PDF 已扫描并加入列表'
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function scanTypedFolder() {
  if (!folderPath.value.trim()) {
    errorMessage.value = '请先输入文件夹路径'
    return
  }
  loading.value = true
  clearNotice()
  try {
    items.value = (await ScanFolder(folderPath.value.trim())) ?? []
    successMessage.value = '文件夹扫描完成'
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function saveSettings(item: PDFItem) {
  clearNotice()
  try {
    await UpdatePDFSettings(
      item.id,
      item.enabled,
      Number(item.pageDuration),
      Number(item.totalDuration),
      item.timingMode
    )
    successMessage.value = `已保存「${item.name}」的设置`
    await loadItems()
  } catch (error) {
    showError(error)
  }
}

async function removeItem(item: PDFItem) {
  if (!window.confirm(`确定从播放列表移除「${item.name}」吗？\n不会删除硬盘上的原始 PDF。`)) return
  try {
    await DeletePDF(item.id)
    items.value = (await ListPDFs()) ?? []
    successMessage.value = '已从播放列表移除，原文件未删除'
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

async function openPreview(item: PDFItem) {
  previewItem.value = item
  previewRotation.value = 0
  previewPDF.value = null
  previewPage.value = 1
  previewTotalPages.value = 0
  previewLoading.value = true
  try {
    const base64 = await GetPDFData(item.id)
    if (base64 === null) throw new Error('PDF 内容为空')
    const binary = atob(base64)
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)

    previewLoadingTask = pdfjsLib.getDocument({ data: bytes })
    const pdf = await previewLoadingTask.promise
    previewPDF.value = pdf
    previewTotalPages.value = pdf.numPages
    await nextTick()
    await renderPreviewPage(pdf, 1)
  } catch (error) {
    showError(error)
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
  const maxWidth = Math.max(320, Math.min(window.innerWidth - 160, 1100))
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
  if (!previewPDF.value) return
  previewRotation.value = (previewRotation.value + direction + 360) % 360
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
  if (enabledCount.value === 0) {
    errorMessage.value = '请先启用至少一个 PDF 文件'
    return
  }
  try {
    await OpenPlaybackWindow(screenId)
  } catch (error) {
    showError(error)
  }
}

onMounted(() => {
  void loadItems()
  void loadScreens()
})
</script>
<template>
  <div class="app-shell">
    <header class="topbar">
      <div class="brand">
        <img class="brand-mark" src="/appicon.png" alt="PDFLoopPlayer 图标" />
        <div>
          <div class="brand-title">PDFLoopPlayer</div>
          <div class="brand-subtitle">本地 PDF 播放列表</div>
        </div>
      </div>
      <div class="top-actions">
        <button class="btn btn-ghost theme-toggle" :aria-label="theme === 'dark' ? '切换到亮色主题' : '切换到暗色主题'" @click="toggleTheme">
          <svg class="theme-toggle-icon" aria-hidden="true" focusable="false" viewBox="0 0 24 24">
            <g v-if="theme === 'dark'">
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5" />
            </g>
            <path v-else d="M20.9 13.35A9 9 0 0 1 10.65 3.1 9 9 0 1 0 20.9 13.35Z" />
          </svg>
          {{ theme === 'dark' ? '亮色主题' : '暗色主题' }}
        </button>
        <button class="btn btn-ghost" :disabled="loading" @click="loadItems">刷新列表</button>
        <button class="btn btn-primary" :disabled="loading" @click="addPDFs">添加 PDF</button>
      </div>
    </header>

    <main class="main-content">
      <section class="intro">
        <div>
          <div class="eyebrow">第一阶段 · 文件与播放列表</div>
          <h1>管理你的 PDF 播放列表</h1>
          <p>添加本地 PDF，调整播放顺序和停留时长，并随时预览文件。</p>
        </div>
        <div class="stage-chip"><span class="pulse"></span> 本地运行</div>
      </section>

      <section class="stats-grid">
        <div class="stat-card">
          <span class="stat-label">PDF 文件</span>
          <strong>{{ items.length }}</strong>
          <span class="stat-hint">播放列表总数</span>
        </div>
        <div class="stat-card">
          <span class="stat-label">已启用</span>
          <strong>{{ enabledCount }}</strong>
          <span class="stat-hint">参与播放的文件</span>
        </div>
        <div class="stat-card">
          <span class="stat-label">文件总大小</span>
          <strong>{{ formatSize(totalSize) }}</strong>
          <span class="stat-hint">本地文件</span>
        </div>
      </section>

      <section class="playback-panel panel">
        <div class="panel-heading">
          <div>
            <h2>自动播放</h2>
            <p>按列表顺序循环播放已启用 PDF，并根据每个文件的停留设置自动翻页。</p>
          </div>
          <div class="playback-actions">
            <button class="btn btn-primary" :disabled="enabledCount === 0" @click="startPlayback('current')">当前屏幕全屏</button>
            <select v-model="selectedScreenId" class="select-input" aria-label="选择播放显示器">
              <option v-for="screen in screens" :key="screen.id" :value="screen.id">
                {{ screen.name }}{{ screen.isPrimary ? '（主屏）' : '' }}
              </option>
            </select>
            <button class="btn btn-outline" :disabled="enabledCount === 0 || !selectedScreenId" @click="startPlayback(selectedScreenId)">在所选屏幕新窗口播放</button>
            <button class="icon-btn" title="刷新显示器列表" @click="loadScreens">刷新屏幕</button>
          </div>
        </div>
        <div v-if="screens.length < 2" class="screen-hint">当前只检测到一个显示器；连接第二屏后点击“刷新屏幕”即可选择。</div>
      </section>
      <section class="import-panel panel">
        <div class="panel-heading">
          <div>
            <h2>导入 PDF</h2>
            <p>可选择多个 PDF，也可扫描文件夹中的第一层文件。</p>
          </div>
          <button class="btn btn-outline" :disabled="loading" @click="addFolder">选择文件夹</button>
        </div>
        <div class="folder-row">
          <input
            v-model="folderPath"
            class="text-input"
            placeholder="输入文件夹路径，例如 D:\资料\公告"
            @keyup.enter="scanTypedFolder"
          />
          <button class="btn btn-dark" :disabled="loading" @click="scanTypedFolder">扫描目录</button>
        </div>
      </section>

      <div v-if="errorMessage" class="notice notice-error">{{ errorMessage }}</div>
      <div v-if="successMessage" class="notice notice-success">{{ successMessage }}</div>

      <section class="list-panel panel">
        <div class="panel-heading list-heading">
          <div>
            <h2>播放列表 <span class="count-pill">{{ items.length }}</span></h2>
            <p>调整文件顺序和启用状态，设置每页或整个 PDF 的播放时长。</p>
          </div>
          <input v-model="filterText" class="search-input" placeholder="搜索文件名或路径" />
        </div>

        <div v-if="loading" class="empty-state">正在处理…</div>
        <div v-else-if="filteredItems.length === 0" class="empty-state">
          <div class="empty-icon">PDF</div>
          <strong>{{ items.length ? '没有匹配的文件' : '播放列表还是空的' }}</strong>
          <span>{{ items.length ? '尝试更换搜索关键词' : '添加 PDF 文件或选择文件夹开始使用' }}</span>
          <button v-if="!items.length" class="btn btn-primary" @click="addPDFs">添加第一个 PDF</button>
        </div>

        <div v-else class="table-wrap">
          <table>
            <thead>
              <tr>
                <th class="order-col">顺序</th>
                <th>文件</th>
                <th>播放规则</th>
                <th>启用</th>
                <th class="actions-col">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(item, index) in filteredItems" :key="item.id">
                <td><span class="order-number">{{ String(index + 1).padStart(2, '0') }}</span></td>
                <td>
                  <div class="file-cell">
                    <div class="pdf-icon">PDF</div>
                    <div class="file-info">
                      <strong>{{ item.name }}</strong>
                      <span :title="item.path">{{ item.path }}</span>
                      <small>{{ formatSize(item.fileSize) }}</small>
                    </div>
                  </div>
                </td>
                <td>
                  <div class="rule-cell">
                    <select v-model="item.timingMode" class="select-input">
                      <option value="page">每页停留</option>
                      <option value="document">整个 PDF 时长</option>
                    </select>
                    <label v-if="item.timingMode === 'page'" class="duration-input">
                      <input v-model.number="item.pageDuration" type="number" min="1" max="3600" />
                      <span>秒 / 页</span>
                    </label>
                    <label v-else class="duration-input">
                      <input v-model.number="item.totalDuration" type="number" min="1" max="86400" />
                      <span>秒 / 文件</span>
                    </label>
                  </div>
                </td>
                <td>
                  <label class="switch">
                    <input v-model="item.enabled" type="checkbox" @change="saveSettings(item)" />
                    <span class="slider"></span>
                  </label>
                </td>
                <td>
                  <div class="row-actions">
                    <button class="icon-btn move-btn" title="上移" aria-label="上移" :disabled="index === 0" @click="moveItem(item, -1)"><svg aria-hidden="true" viewBox="0 0 20 20"><path d="M10 3 4 9h3v8h6V9h3z" /></svg><span>上移</span></button>
                    <button class="icon-btn move-btn" title="下移" aria-label="下移" :disabled="index === filteredItems.length - 1" @click="moveItem(item, 1)"><svg aria-hidden="true" viewBox="0 0 20 20"><path d="m10 17 6-6h-3V3H7v8H4z" /></svg><span>下移</span></button>
                    <button class="icon-btn preview-btn" title="预览 PDF" @click="openPreview(item)">预览</button>
                    <button class="icon-btn danger-btn" title="从列表移除" @click="removeItem(item)">删除</button>
                    <button class="icon-btn save-btn" title="保存播放设置" @click="saveSettings(item)">保存</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <footer class="footer">
        <span>PDFLoopPlayer · 作者 <a href="https://github.com/userfhy" target="_blank" rel="noopener noreferrer">userfhy</a> · <a href="https://github.com/userfhy/PDFLoopPlayer" target="_blank" rel="noopener noreferrer">GitHub 开源仓库</a> · <a href="https://github.com/userfhy/PDFLoopPlayer/blob/main/LICENSE" target="_blank" rel="noopener noreferrer">MIT License</a></span>
        <span>第一阶段：文件管理与 PDF 预览</span>
      </footer>
    </main>

    <div v-if="previewItem" class="preview-overlay" @click.self="closePreview">
      <div class="preview-window">
        <header class="preview-header">
          <div>
            <strong>{{ previewItem.name }}</strong>
            <span>PDF 预览</span>
          </div>
          <button class="close-btn" aria-label="关闭预览" @click="closePreview">×</button>
        </header>
        <div class="preview-content">
          <div v-if="previewLoading" class="preview-loading">正在渲染 PDF…</div>
          <canvas ref="previewCanvas"></canvas>
        </div>
        <footer class="preview-footer">
          <button class="btn btn-outline" :disabled="previewLoading" @click="rotatePreview(-90)">左旋转</button>
          <button class="btn btn-outline" :disabled="previewPage <= 1 || previewLoading" @click="changePreviewPage(-1)">上一页</button>
          <span>Page {{ previewPage }} / {{ previewTotalPages }} ? {{ previewRotation }}?</span>
          <button class="btn btn-outline" :disabled="previewPage >= previewTotalPages || previewLoading" @click="changePreviewPage(1)">下一页</button>
          <button class="btn btn-outline" :disabled="previewLoading" @click="rotatePreview(90)">右旋转</button>
        </footer>
      </div>
    </div>
  </div>
</template>


