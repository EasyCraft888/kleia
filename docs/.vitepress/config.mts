import { readFileSync } from 'node:fs'
import { defineConfig, type DefaultTheme } from 'vitepress'
import { withMermaid } from 'vitepress-plugin-mermaid'
import sommaire from '../utilisateur/sommaire.json' with { type: 'json' }

// Guide utilisateur : même ordre et mêmes titres que l'aide de l'application.
function guideUtilisateur(): DefaultTheme.SidebarItem[] {
  return sommaire.pages.map((slug) => {
    const source = readFileSync(new URL(`../utilisateur/${slug}.md`, import.meta.url), 'utf8')
    const titre = /^# (.+)$/m.exec(source)?.[1] ?? slug
    return { text: titre, link: slug === 'index' ? '/utilisateur/' : `/utilisateur/${slug}` }
  })
}

// docs/ est à la fois la racine du site et un dossier lisible sur GitHub :
// les liens entre pages restent des liens Markdown relatifs vers des .md.
export default withMermaid(
  defineConfig({
    lang: 'fr-FR',
    title: 'Kleia',
    description:
      "Assistant de bureau : architecture, conception et décisions d'architecture.",
    cleanUrls: true,
    lastUpdated: true,

    // Maquettes exportées (HTML autonome) et copies de travail : hors du site.
    srcExclude: ['UI mockups for priority screens/**', 'node_modules/**'],

    // README.md s'affiche sur GitHub ; VitePress attend index.md.
    rewrites: {
      'adr/README.md': 'adr/index.md',
    },

    themeConfig: {
      nav: [
        { text: 'Utilisation', link: '/utilisateur/', activeMatch: '/utilisateur/' },
        { text: 'Développement', link: '/guide/demarrage', activeMatch: '/guide/' },
        { text: 'Conception', link: '/conception/specifications', activeMatch: '/conception/' },
        { text: 'ADR', link: '/adr/', activeMatch: '/adr/' },
        { text: 'Audits', link: '/audit/', activeMatch: '/audit/' },
      ],

      sidebar: {
        '/utilisateur/': [{ text: 'Guide utilisateur', items: guideUtilisateur() }],
        '/guide/': [
          {
            text: 'Guide du développeur',
            items: [
              { text: 'Démarrage', link: '/guide/demarrage' },
              { text: 'Architecture', link: '/guide/architecture' },
              { text: 'Contributing', link: '/guide/contribuer' },
              { text: 'Writing a plugin', link: '/guide/writing-a-plugin' },
            ],
          },
        ],
        '/conception/': [
          {
            text: 'Conception',
            items: [
              { text: 'Spécifications fonctionnelles', link: '/conception/specifications' },
              { text: 'Design brief', link: '/conception/design-brief' },
              { text: 'Schedules', link: '/conception/schedules' },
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
            ],
          },
        ],
        '/adr/': [
          {
            text: "Décisions d'architecture",
            items: [
              { text: 'Index', link: '/adr/' },
              { text: '0001 – Architecture hexagonale', link: '/adr/0001-architecture-hexagonale' },
              { text: '0002 – Wails v3', link: '/adr/0002-wails-v3' },
              { text: '0003 – Plugins Wasm', link: '/adr/0003-plugins-wasm' },
              { text: '0004 – MCP plutôt que gRPC', link: '/adr/0004-mcp-plutot-que-grpc' },
              { text: '0005 – Modèle Command', link: '/adr/0005-modele-command' },
              { text: '0006 – Doc utilisateur embarquée', link: '/adr/0006-documentation-utilisateur-embarquee' },
              { text: '0007 – Stratégie de tests', link: '/adr/0007-strategie-de-tests' },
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
            ],
          },
        ],
      },

      outline: { level: [2, 3], label: 'Sur cette page' },
      docFooter: { prev: 'Page précédente', next: 'Page suivante' },
      lastUpdated: { text: 'Mis à jour le' },
      darkModeSwitchLabel: 'Apparence',
      lightModeSwitchTitle: 'Passer au thème clair',
      darkModeSwitchTitle: 'Passer au thème sombre',
      sidebarMenuLabel: 'Menu',
      returnToTopLabel: 'Retour en haut',
      langMenuLabel: 'Langue',
      notFound: {
        title: 'Page introuvable',
        quote: "Cette page n'existe pas ou a été déplacée.",
        linkText: "Retour à l'accueil",
      },

      search: {
        provider: 'local',
        options: {
          translations: {
            button: { buttonText: 'Rechercher', buttonAriaLabel: 'Rechercher' },
            modal: {
              displayDetails: 'Afficher la liste détaillée',
              resetButtonTitle: 'Effacer la recherche',
              backButtonTitle: 'Fermer la recherche',
              noResultsText: 'Aucun résultat pour',
              footer: {
                selectText: 'pour sélectionner',
                navigateText: 'pour naviguer',
                closeText: 'pour fermer',
              },
            },
          },
        },
      },
    },

    mermaid: {},

    // Mermaid pèse plus de 500 ko : l'avertissement de Rollup n'apporte rien.
    vite: { build: { chunkSizeWarningLimit: 4000 } },

  }),
)
