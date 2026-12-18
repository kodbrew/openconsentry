import { defineConfig } from 'vitepress'

export default defineConfig({
  title: 'OpenConsentry',
  description: 'Self-hosted legal documents, consent gates and tamper-evident evidence for your applications.',
  base: '/openconsentry/',
  cleanUrls: true,
  ignoreDeadLinks: [/^https?:\/\/localhost/],
  // Maintainer notes, not part of the site.
  srcExclude: ['BACKLOG.md'],
  lastUpdated: false,
  sitemap: { hostname: 'https://kodbrew.github.io/openconsentry/' },
  head: [
    ['link', { rel: 'icon', href: '/openconsentry/favicon.ico', sizes: '32x32' }],
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/openconsentry/favicon.svg' }],
    ['link', { rel: 'apple-touch-icon', href: '/openconsentry/apple-touch-icon.png' }],
    ['link', { rel: 'manifest', href: '/openconsentry/site.webmanifest' }],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:site_name', content: 'OpenConsentry' }],
    ['meta', { property: 'og:image', content: 'https://kodbrew.github.io/openconsentry/og.png' }],
    ['meta', { name: 'twitter:card', content: 'summary_large_image' }],
  ],
  // Each page names its own address, so search engines index one URL per page.
  transformPageData(pageData) {
    const url = `https://kodbrew.github.io/openconsentry/${pageData.relativePath}`.replace(/(^|\/)index\.md$/, '$1').replace(/\.md$/, '')
    pageData.frontmatter.head ??= []
    pageData.frontmatter.head.push(
      ['link', { rel: 'canonical', href: url }],
      ['meta', { property: 'og:url', content: url }],
      ['meta', { property: 'og:title', content: pageData.title ? `${pageData.title} | OpenConsentry` : 'OpenConsentry' }],
      ['meta', { property: 'og:description', content: pageData.description || 'Self-hosted legal documents, consent gates and tamper-evident evidence for your applications.' }],
    )
  },
  themeConfig: {
    logo: '/mark.svg',
    nav: [
      { text: 'Guide', link: '/guide/how-it-works' },
      { text: 'API', link: '/reference/api' },
      { text: 'SDKs', link: '/sdk/node' },
      { text: 'Integrating', link: '/integrate/web' },
      { text: 'Self-hosting', link: '/self-hosting/production' },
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
        text: 'How the system works',
        items: [
          { text: 'Overview', link: '/system/overview' },
          { text: 'Documents and versions', link: '/system/documents' },
          { text: 'Gates', link: '/system/gates' },
          { text: 'Evidence', link: '/system/evidence' },
          { text: 'Personal data', link: '/system/privacy' },
          { text: 'Access and security', link: '/system/access' },
        ],
      },
      {
        text: 'Integrating',
        items: [
          { text: 'Web apps (React, Next.js)', link: '/integrate/web' },
          { text: 'Mobile apps (React Native, Expo)', link: '/integrate/mobile' },
          { text: 'iOS apps (SwiftUI)', link: '/integrate/ios' },
          { text: 'Android apps (Compose)', link: '/integrate/android' },
          { text: 'Flutter apps', link: '/integrate/flutter' },
          { text: 'Backends (Express, Next.js, NestJS)', link: '/integrate/backend' },
          { text: 'Go services', link: '/integrate/go' },
          { text: 'Kotlin and Java services', link: '/integrate/kotlin' },
          { text: 'Any language (HTTP)', link: '/integrate/http' },
          { text: 'Your own consent screen', link: '/integrate/custom-ui' },
          { text: 'Clickwrap', link: '/integrate/clickwrap' },
          { text: 'Theming the consent UI', link: '/integrate/theming' },
          { text: 'Common tasks', link: '/integrate/recipes' },
          { text: 'Testing', link: '/integrate/testing' },
        ],
      },
      {
        text: 'SDKs',
        items: [
          { text: 'Node.js', link: '/sdk/node' },
          { text: 'React', link: '/sdk/react' },
          { text: 'React Native', link: '/sdk/react-native' },
          { text: 'Swift (iOS)', link: '/sdk/swift' },
          { text: 'Flutter', link: '/sdk/flutter' },
          { text: 'Go', link: '/sdk/go' },
          { text: 'Kotlin and Java', link: '/sdk/kotlin' },
          { text: 'Android (Compose)', link: '/sdk/android' },
        ],
      },
      {
        text: 'Self-hosting',
        items: [
          { text: 'Running in production', link: '/self-hosting/production' },
          { text: 'Connecting Authentik', link: '/self-hosting/authentik' },
          { text: 'Other OIDC providers', link: '/self-hosting/oidc' },
          { text: 'Backups and upgrades', link: '/self-hosting/operations' },
          { text: 'Logs, metrics and traces', link: '/self-hosting/observability' },
          { text: 'Troubleshooting and recovery', link: '/self-hosting/troubleshooting' },
        ],
      },
      {
        text: 'Development',
        items: [
          { text: 'Setting up', link: '/development/setup' },
          { text: 'Tests', link: '/development/testing' },
          { text: 'Releasing', link: '/development/releasing' },
          { text: 'Contributing', link: '/development/contributing' },
          { text: 'Repository settings', link: '/development/repository' },
        ],
      },
      {
        text: 'Reference',
        items: [
          { text: 'HTTP API', link: '/reference/api' },
          { text: 'Management API', link: '/reference/management-api' },
          { text: 'Configuration', link: '/reference/configuration' },
          { text: 'Deployment', link: '/reference/deployment' },
          { text: 'Architecture', link: '/reference/architecture' },
        ],
      },
    ],
    socialLinks: [{ icon: 'github', link: 'https://github.com/kodbrew/openconsentry' }],
    search: { provider: 'local' },
    editLink: { pattern: 'https://github.com/kodbrew/openconsentry/edit/master/docs/:path' },
    footer: { message: 'Server under AGPL-3.0, SDKs under Apache-2.0.' },
  },
})
