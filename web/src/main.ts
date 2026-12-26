import { createApp } from 'vue'
import App from './App.vue'
import { nativeAndroid } from './api'
import './style.css'
import './layout.css'
if (nativeAndroid) document.documentElement.dataset.android = ''
createApp(App).mount('#app')
// Some mobile browsers expose only part of the Service Worker API.
async function registerWorker() {
  await navigator.serviceWorker?.register?.('/sw.js')
}
if (!nativeAndroid) void registerWorker().catch(() => {}) // The notification panel reports unavailable workers.
