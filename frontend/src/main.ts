import { createApp } from 'vue'
import App from './App.vue'
import Playback from './Playback.vue'
import { initLanguage } from './i18n'
import './style.css'

const root = new URLSearchParams(window.location.search).get('playback') === '1' ? Playback : App
void initLanguage().finally(() => createApp(root).mount('#app'))