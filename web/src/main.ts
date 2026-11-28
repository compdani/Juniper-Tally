import { createApp } from 'vue'
import { createWebHistory } from 'vue-router'
import App from '@/App.vue'
import { ensureFragmentCaptured } from '@/auth/fragment'
import { i18n, bootLocale } from '@/i18n'
import { createAppRouter } from '@/router'
import '@/styles/app.css'

ensureFragmentCaptured(window.location, window.history)
bootLocale(window.sessionStorage, window.navigator.language)

const router = createAppRouter(createWebHistory())

createApp(App).use(router).use(i18n).mount('#app')
