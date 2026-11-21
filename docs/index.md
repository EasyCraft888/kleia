---
layout: home

hero:
  name: Kleia
  text: Une assistante de direction sur votre bureau
  tagline: Notes, tâches, emails, fichiers et recherche web. Les outils s'exécutent en local, le modèle ne fait que proposer.
  actions:
    - theme: brand
      text: Démarrer
      link: /guide/demarrage
    - theme: alt
      text: Architecture
      link: /guide/architecture
    - theme: alt
      text: Spécifications
      link: /conception/specifications

features:
  - title: Outils locaux, modèle distant
    details: Le modèle reçoit la liste des outils et demande un appel. Le backend Go l'exécute sur la machine et ne renvoie que le résultat.
    link: /conception/specifications#principe-des-outils-locaux-avec-un-modele-distant
  - title: Architecture hexagonale
    details: Le domaine n'importe que les ports. depguard et une règle ESLint font échouer la CI sur tout import interdit.
    link: /adr/0001-architecture-hexagonale
  - title: Noyau de sécurité
    details: Chaque appel d'outil passe par une Command validée contre son schéma, la politique de validation et la règle de contamination.
    link: /adr/0005-modele-command
  - title: Plusieurs fournisseurs
    details: Anthropic, OpenRouter et LM Studio en local derrière un même port LLM, avec capacités, reprises et réponses rejouées en test.
    link: /conception/specifications#contrat-du-port-llm
---
