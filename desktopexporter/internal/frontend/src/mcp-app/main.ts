import '@/fonts.css'
import '../app.css'
import { mount } from 'svelte'
import { restoreSavedTheme } from '@/state/theme.svelte'
import { initTooltipWarmth } from '@/utils/tooltip-warmth'
import McpCanvasApp from './McpCanvasApp.svelte'

restoreSavedTheme()

const target = document.getElementById('app')
if (target) {
  mount(McpCanvasApp, { target })
}

initTooltipWarmth()
