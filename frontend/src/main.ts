import { createApp } from 'vue'
import App from './App.vue'
import Playback from './Playback.vue'
import './style.css'

const root = new URLSearchParams(window.location.search).get('playback') === '1' ? Playback : App
createApp(root).mount('#app')