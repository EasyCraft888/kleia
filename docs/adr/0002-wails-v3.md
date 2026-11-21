# 0002 – Wails v3 pour l'application de bureau

- Statut : acceptée
- Date : 2026-11-21

## Contexte

L'application est un assistant de bureau multiplateforme (macOS, Windows,
Linux) : fenêtre principale, icône dans la barre système, notifications
natives, plusieurs fenêtres à terme. Le backend est écrit en Go, choisi pour
sa simplicité, sa compilation en un binaire unique et wazero, l'environnement
Wasm sans dépendance utilisé pour les plugins (voir 0003). L'interface doit
être riche et générée en partie à la volée, ce qui pousse vers les technologies
web.

Options étudiées :

- **Electron** : écosystème mûr, mais backend Node.js (deux langages côté
  serveur ou un sous-processus Go), binaires lourds, Chromium embarqué.
- **Tauri** : WebView natif et binaires légers, mais backend Rust, alors que
  le reste du projet est en Go.
- **Wails v2** : Go et WebView natif, mais une seule fenêtre et pas de barre
  système.
- **Wails v3** : Go et WebView natif, multi-fenêtres, barre système, menus
  natifs, services liés au frontend avec génération de bindings typés. Version
  3.0.0 stable le 26 octobre 2026, 3.1.0 le 1er novembre 2026.

## Décision

L'application utilise Wails v3 (3.1.0 au démarrage du projet), avec un
frontend React en TypeScript strict. Les bindings TypeScript sont générés
depuis les services Go et ne sont jamais édités à la main. Le projet suit les
conventions de Wails v3 : `Taskfile.yml` et dossier `build/` par système.

## Conséquences

- Un seul langage côté backend ; la logique reste en Go, testable sans
  interface.
- Binaires légers, mais rendu dépendant du WebView du système (WebKit sous
  macOS et Linux, WebView2 sous Windows) : les tests d'interface doivent
  couvrir les trois.
- Sous Linux, dépendance à GTK 4 et WebKitGTK 6.0 à la compilation.
- Wails v3 est récent : surveiller les correctifs, épingler la version de la
  CLI et du runtime (`@wailsio/runtime`) et vérifier ce qu'il propose pour la
  signature et les mises à jour avant d'écrire du code maison.
- Wails reste un adaptateur (`internal/adapters/wails`) : le domaine n'en
  dépend pas (voir 0001).
