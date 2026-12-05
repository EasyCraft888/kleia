import { defineConfig, type DefaultTheme } from 'vitepress'
import { withMermaid } from 'vitepress-plugin-mermaid'
import { existsSync, readFileSync } from 'node:fs'
import toc from '../user/toc.json' with { type: 'json' }

// User guide: same order and same titles as the in-app help. English is the
// source (docs/user); docs/user/fr holds the French translation, and a page
// without translation links to its English page (ADR 0040).
function guideSidebar(locale: 'en' | 'fr'): DefaultTheme.SidebarItem[] {
  return toc.pages.map((slug) => {
    const translated = locale === 'fr' && existsSync(new URL(`../user/fr/${slug}.md`, import.meta.url))
    const dir = translated ? 'user/fr' : 'user'
    const source = readFileSync(new URL(`../${dir}/${slug}.md`, import.meta.url), 'utf8')
    const title = /^# (.+)$/m.exec(source)?.[1] ?? slug
    return { text: title, link: slug === 'index' ? `/${dir}/` : `/${dir}/${slug}` }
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
        { text: 'User guide', link: '/user/', activeMatch: '/user/' },
        { text: 'Development', link: '/guide/getting-started', activeMatch: '/guide/' },
        { text: 'Design', link: '/design/specifications', activeMatch: '/design/' },
        { text: 'ADR', link: '/adr/', activeMatch: '/adr/' },
        { text: 'Audits', link: '/audit/', activeMatch: '/audit/' },
      ],

      sidebar: {
        '/user/fr/': [
          { text: 'Guide utilisateur (français)', items: guideSidebar('fr') },
          { text: 'English', items: [{ text: 'User guide', link: '/user/' }] },
        ],
        '/user/': [
          { text: 'User guide', items: guideSidebar('en') },
          { text: 'Français', items: [{ text: 'Guide utilisateur', link: '/user/fr/' }] },
        ],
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
              { text: 'Schedules', link: '/design/schedules' },
              { text: 'Kleia server', link: '/design/kleia-server' },
              { text: 'Sub-agents', link: '/design/subagents' },
            ],
          },
        ],
        '/audit/': [
          {
            text: 'Audits',
            items: [
              { text: 'Index', link: '/audit/' },
              { text: '2026-11-21 – Architecture and security', link: '/audit/2026-11-21-architecture-security' },
              { text: '2026-11-21 – UX and UI', link: '/audit/2026-11-21-ux-ui' },
              { text: '2026-11-23 – Architecture and security', link: '/audit/2026-11-23-architecture-security' },
              { text: '2026-11-26 – Architecture and security', link: '/audit/2026-11-26-architecture-security' },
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
              { text: '0009 – Generated forms from JSON Schema', link: '/adr/0009-generated-forms-json-schema' },
              { text: '0010 – i18next for translations', link: '/adr/0010-i18n-library' },
              { text: '0011 – Structured tool results for views', link: '/adr/0011-structured-tool-results' },
              { text: '0012 – Handler raises the untrusted mark', link: '/adr/0012-handler-raises-untrusted-mark' },
              { text: '0013 – MCP client', link: '/adr/0013-mcp-client' },
              { text: '0014 – Local semantic search', link: '/adr/0014-local-semantic-search' },
              { text: '0017 – Skills', link: '/adr/0017-skills' },
              { text: '0018 – go-imap v2 for IMAP', link: '/adr/0018-imap-library' },
              { text: '0019 – Module accounts', link: '/adr/0019-module-accounts' },
              { text: '0020 – go-smtp for SMTP', link: '/adr/0020-smtp-library' },
              { text: '0021 – Tool preparation', link: '/adr/0021-tool-preparation' },
              { text: '0022 – Untrusted email HTML', link: '/adr/0022-untrusted-email-html' },
              { text: '0023 – Edited arguments reported', link: '/adr/0023-edited-arguments-reported-to-the-model' },
              { text: '0024 – Copy to the Sent folder', link: '/adr/0024-sent-copy' },
              { text: '0025 – Tool warnings in the journal', link: '/adr/0025-tool-warnings-in-the-journal' },
              { text: '0026 – Replies: one bounded read before approval', link: '/adr/0026-reply-threading' },
              { text: '0027 – OAuth 2.0 sign-in for mail providers', link: '/adr/0027-oauth-sign-in-for-mail-providers' },
              { text: '0028 – Connecting an account in the settings', link: '/adr/0028-account-connection-in-settings' },
              { text: '0029 – Installed mail apps through their automation interface', link: '/adr/0029-mail-app-automation' },
              { text: '0030 – Attachments', link: '/adr/0030-attachments' },
              { text: '0031 – Wasm plugin crash', link: '/adr/0031-wasm-plugin-crash' },
              { text: '0032 – Plugin acceptance marker', link: '/adr/0032-plugin-acceptance-marker' },
              { text: '0033 – Plugin archive format', link: '/adr/0033-plugin-archive' },
              { text: '0034 – Wasm host ABI', link: '/adr/0034-wasm-host-abi' },
              { text: '0035 – Plugin signature envelope', link: '/adr/0035-plugin-signature-envelope' },
              { text: '0036 – Incognito mode: suspending the recording, never the checks', link: '/adr/0036-incognito-mode' },
              { text: '0037 – Local transcription', link: '/adr/0037-local-transcription' },
              { text: '0038 – Audio and video transcripts', link: '/adr/0038-audio-video-transcripts' },
              { text: '0039 – Dictation', link: '/adr/0039-dictation' },
              { text: '0040 – User guide language and layout', link: '/adr/0040-user-guide-language-and-layout' },
              { text: "0041 – Kleia's own Google OAuth client", link: '/adr/0041-kleia-google-client' },
              { text: "0042 – Gmail signs in with Kleia's client only", link: '/adr/0042-gmail-kleia-client-only' },
              { text: '0043 – A catalog of well-known MCP servers', link: '/adr/0043-mcp-catalog' },
              { text: '0044 – OAuth sign-in for remote MCP servers', link: '/adr/0044-mcp-oauth-sign-in' },
              { text: '0045 – An optional Kleia server and account', link: '/adr/0045-optional-kleia-server' },
              { text: '0046 – Rich Markdown rendering: code, math, diagrams', link: '/adr/0046-rich-markdown-rendering' },
              { text: '0047 – Local web page reading', link: '/adr/0047-local-web-page-reading' },
              { text: '0048 – Configurable contamination', link: '/adr/0048-configurable-contamination' },
              { text: '0049 – Kleia\'s own GitHub OAuth app', link: '/adr/0049-kleia-github-client' },
              { text: '0050 – ask_user uses the full form subset', link: '/adr/0050-ask-user-full-form-subset' },
              { text: '0051 – Repeated groups and conditional fields', link: '/adr/0051-repeated-groups-conditional-fields' },
              { text: '0052 – Conversation scratchpad', link: '/adr/0052-conversation-scratchpad' },
              { text: '0053 – Allowlisted CLI runner', link: '/adr/0053-allowlisted-cli-runner' },
              { text: '0054 – Bash tool sandbox', link: '/adr/0054-bash-tool-sandbox' },
              { text: '0057 – Provider choice per capability', link: '/adr/0057-provider-choice-per-capability' },
              { text: '0058 – Qdrant knowledge index', link: '/adr/0058-qdrant-knowledge-index' },
              { text: '0059 – Sub-agents', link: '/adr/0059-sub-agents' },
              { text: '0060 – Usage of a tool\'s model calls', link: '/adr/0060-tool-model-usage' },
              { text: '0061 – Background sub-agents', link: '/adr/0061-background-sub-agents' },
              { text: '0062 – Running sub-agents in the interface', link: '/adr/0062-running-sub-agents-in-the-interface' },
              { text: '0063 – Agent profiles', link: '/adr/0063-agent-profiles' },
              { text: '0064 – Search scopes', link: '/adr/0064-search-scopes' },
              { text: '0065 – Self-hosted Kleia toolkit', link: '/adr/0065-self-hosted-toolkit' },
              { text: '0066 – Local sources in the index', link: '/adr/0066-local-sources-in-the-index' },
              { text: '0067 – EPUB through the toolkit', link: '/adr/0067-epub-through-the-toolkit' },
              { text: '0068 – Email indexing', link: '/adr/0068-email-indexing' },
              { text: '0069 – Conversation settings and policy resolution', link: '/adr/0069-conversation-settings-and-policy-resolution' },
              { text: '0070 – Summary of the commands to confirm', link: '/adr/0070-summary-of-commands-to-confirm' },
              { text: '0079 – Permission constraints and requests', link: '/adr/0079-permission-constraints-and-requests' },
              { text: '0080 – Calendar', link: '/adr/0080-calendar' },
              { text: '0081 – Contacts', link: '/adr/0081-contacts' },
              { text: '0082 – Projects', link: '/adr/0082-projects' },
              { text: '0083 – Qdrant over gRPC', link: '/adr/0083-qdrant-over-grpc' },
              { text: '0084 – Toolkit gateway over gRPC', link: '/adr/0084-toolkit-gateway-over-grpc' },
              { text: '0085 – Email attachments', link: '/adr/0085-email-attachments' },
              { text: '0086 – Refocus', link: '/adr/0086-refocus' },
              { text: '0087 – Code execution', link: '/adr/0087-code-execution' },
              { text: '0088 – Artifacts', link: '/adr/0088-artifacts' },
              { text: '0089 – Failed turns and resume', link: '/adr/0089-failed-turns-and-resume' },
              { text: '0090 – Edit and resend', link: '/adr/0090-edit-and-resend' },
              { text: '0091 – Forking a conversation', link: '/adr/0091-forking-a-conversation' },
              { text: '0092 – Calls the user approved beforehand', link: '/adr/0092-calls-the-user-approved-beforehand' },
              { text: '0093 – The toolkit on a standalone VM', link: '/adr/0093-toolkit-on-a-standalone-vm' },
              { text: '0094 – Idempotent VM setup and Vector logs', link: '/adr/0094-toolkit-vm-idempotent-setup-and-vector-logs' },
              { text: '0095 – The toolkit VM behind a NAT', link: '/adr/0095-toolkit-vm-behind-nat' },
              { text: '0097 – The gateway\'s one HTTP route: GET /health', link: '/adr/0097-toolkit-gateway-health-route' },
              { text: '0098 – A light model for micro-features', link: '/adr/0098-light-model' },
              { text: '0099 – Programs back: CLI runner and bash', link: '/adr/0099-programs-back' },
            ],
          },
        ],
      },

      outline: { level: [2, 3] },

      search: { provider: 'local' },
    },

    mermaid: {},

    // Mermaid weighs more than 500 kB: Rollup's warning adds nothing.
    vite: {
      build: { chunkSizeWarningLimit: 4000 },
      // vitepress-plugin-mermaid pre-bundles a hard-coded list of mermaid's
      // CommonJS deps by bare name, which pnpm cannot resolve from docs/ and
      // which misses newer ones (fastdom). Unbundled, mermaid's ESM imports
      // of them throw in dev and every page stays blank. Pre-bundling
      // mermaid itself covers all its deps.
      optimizeDeps: { include: ['mermaid'] },
    },

  }),
)
