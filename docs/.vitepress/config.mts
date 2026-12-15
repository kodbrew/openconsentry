import { defineConfig } from 'vitepress'

export default defineConfig({
  title: 'OpenConsentry',
  description: 'Self-hosted legal documents, consent gates and tamper-evident evidence for your applications.',
  base: '/openconsentry/',
  cleanUrls: true,
  ignoreDeadLinks: [/^https?:\/\/localhost/],
  lastUpdated: false,
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: '/openconsentry/mark.svg' }]],
  themeConfig: {
    logo: '/mark.svg',
    nav: [
      { text: 'Guide', link: '/guide/how-it-works' },
      { text: 'API', link: '/reference/api' },
      { text: 'SDKs', link: '/sdk/node' },
      { text: 'Self-hosting', link: '/reference/deployment' },
    ],
    sidebar: [
      {
        text: 'Guide',
        items: [
          { text: 'How it works', link: '/guide/how-it-works' },
          { text: 'Quick start', link: '/guide/quickstart' },
          { text: 'Concepts', link: '/guide/concepts' },
          { text: 'Adding a gate to your app', link: '/guide/integrate' },
          { text: 'Moving from another system', link: '/guide/import' },
        ],
      },
      {
        text: 'SDKs',
        items: [
          { text: 'Node.js', link: '/sdk/node' },
          { text: 'React', link: '/sdk/react' },
          { text: 'Go', link: '/sdk/go' },
        ],
      },
      {
        text: 'Reference',
        items: [
          { text: 'HTTP API', link: '/reference/api' },
          { text: 'Configuration', link: '/reference/configuration' },
          { text: 'Deployment', link: '/reference/deployment' },
          { text: 'Architecture', link: '/reference/architecture' },
        ],
      },
    ],
    socialLinks: [{ icon: 'github', link: 'https://github.com/kodbrew/openconsentry' }],
    search: { provider: 'local' },
    editLink: { pattern: 'https://github.com/kodbrew/openconsentry/edit/main/docs/:path' },
    footer: { message: 'Server under AGPL-3.0, SDKs under Apache-2.0.' },
  },
})
