import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import './diagrams/diagrams.css'
import GateSequence from './diagrams/GateSequence.vue'

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component('GateSequence', GateSequence)
  },
} satisfies Theme
