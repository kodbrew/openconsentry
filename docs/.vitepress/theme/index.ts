import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import './diagrams/diagrams.css'
import './screenshots.css'
import GateSequence from './diagrams/GateSequence.vue'
import SystemContext from './diagrams/SystemContext.vue'
import DataModel from './diagrams/DataModel.vue'
import HashChain from './diagrams/HashChain.vue'
import VersionLifecycle from './diagrams/VersionLifecycle.vue'

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component('GateSequence', GateSequence)
    app.component('SystemContext', SystemContext)
    app.component('DataModel', DataModel)
    app.component('HashChain', HashChain)
    app.component('VersionLifecycle', VersionLifecycle)
  },
} satisfies Theme
