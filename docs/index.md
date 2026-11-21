---
layout: home

hero:
  name: Kleia
  text: An executive assistant on your desktop
  tagline: Notes, tasks, emails, files and web search. The tools run locally, the model only proposes.
  actions:
    - theme: brand
      text: User guide
      link: /utilisateur/
    - theme: alt
      text: Develop
      link: /guide/getting-started
    - theme: alt
      text: Architecture
      link: /guide/architecture

features:
  - title: Local tools, remote model
    details: The model receives the list of tools and requests a call. The Go backend executes it on the machine and returns only the result.
    link: /design/specifications#principle-of-local-tools-with-a-remote-model
  - title: Hexagonal architecture
    details: The domain imports only the ports. depguard and an ESLint rule fail CI on any forbidden import.
    link: /adr/0001-hexagonal-architecture
  - title: Security core
    details: Every tool call goes through a Command validated against its schema, the validation policy and the taint rule.
    link: /adr/0005-command-model
  - title: Several providers
    details: Anthropic, OpenRouter and LM Studio locally behind a single LLM port, with capabilities, retries and responses replayed in tests.
    link: /design/specifications#llm-port-contract
---
