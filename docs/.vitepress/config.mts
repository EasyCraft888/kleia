import { readFileSync } from 'node:fs'
import { defineConfig, type DefaultTheme } from 'vitepress'
import { withMermaid } from 'vitepress-plugin-mermaid'
import sommaire from '../utilisateur/sommaire.json' with { type: 'json' }

// User guide: same order and same titles as the in-app help.
function guideUtilisateur(): DefaultTheme.SidebarItem[] {
  return sommaire.pages.map((slug) => {
    const source = readFileSync(new URL(`../utilisateur/${slug}.md`, import.meta.url), 'utf8')
    const titre = /^# (.+)$/m.exec(source)?.[1] ?? slug
    return { text: titre, link: slug === 'index' ? '/utilisateur/' : `/utilisateur/${slug}` }
  })
}

// docs/ is both the site root and a folder readable on GitHub: links between
// pages stay relative Markdown links to .md files.
export default withMermaid(
  defineConfig({
    lang: 'en-US',
    title: 'Kleia',
    description: 'Desktop assistant: architecture, design and architecture decisions.',
    cleanUrls: true,
    lastUpdated: true,

    // Exported mock-ups (standalone HTML) and working copies: kept out of the site.
    srcExclude: ['UI mockups for priority screens/**', 'node_modules/**'],

    // README.md is what GitHub displays; VitePress expects index.md.
    rewrites: {
      'adr/README.md': 'adr/index.md',
    },

    themeConfig: {
      nav: [
        { text: 'User guide', link: '/utilisateur/', activeMatch: '/utilisateur/' },
        { text: 'Development', link: '/guide/getting-started', activeMatch: '/guide/' },
        { text: 'Design', link: '/design/specifications', activeMatch: '/design/' },
        { text: 'ADR', link: '/adr/', activeMatch: '/adr/' },
      ],

      sidebar: {
        '/utilisateur/': [{ text: 'User guide', items: guideUtilisateur() }],
        '/guide/': [
          {
            text: 'Developer guide',
            items: [
              { text: 'Getting started', link: '/guide/getting-started' },
              { text: 'Architecture', link: '/guide/architecture' },
              { text: 'Contributing', link: '/guide/contributing' },
            ],
          },
        ],
        '/design/': [
          {
            text: 'Design',
            items: [
              { text: 'Functional specifications', link: '/design/specifications' },
              { text: 'Design brief', link: '/design/design-brief' },
            ],
          },
        ],
        '/adr/': [
          {
            text: 'Architecture decisions',
            items: [
              { text: 'Index', link: '/adr/' },
              { text: '0001 – Hexagonal architecture', link: '/adr/0001-hexagonal-architecture' },
              { text: '0002 – Wails v3', link: '/adr/0002-wails-v3' },
              { text: '0003 – Wasm plugins', link: '/adr/0003-wasm-plugins' },
              { text: '0004 – MCP rather than gRPC', link: '/adr/0004-mcp-rather-than-grpc' },
              { text: '0005 – Command model', link: '/adr/0005-command-model' },
              { text: '0006 – Embedded user docs', link: '/adr/0006-embedded-user-documentation' },
              { text: '0007 – Test strategy', link: '/adr/0007-test-strategy' },
              { text: '0008 – English as the repository language', link: '/adr/0008-english-repository-language' },
              { text: '0010 – i18next for translations', link: '/adr/0010-i18n-library' },
            ],
          },
        ],
      },

      outline: { level: [2, 3] },

      search: { provider: 'local' },
    },

    mermaid: {},

    // Mermaid weighs more than 500 kB: Rollup's warning adds nothing.
    vite: { build: { chunkSizeWarningLimit: 4000 } },

  }),
)
