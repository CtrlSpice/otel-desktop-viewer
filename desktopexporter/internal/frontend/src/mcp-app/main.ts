import '@/fonts.css'
import '../app.css'
import { mount } from 'svelte'
import { setThemeMode } from '@/state/theme.svelte'
import { initTooltipWarmth } from '@/utils/tooltip-warmth'
import McpCanvasApp from './McpCanvasApp.svelte'

setThemeMode('system', { animate: false, persist: false })

const target = document.getElementById('app')
if (target) {
  mount(McpCanvasApp, { target })
}

initTooltipWarmth()
