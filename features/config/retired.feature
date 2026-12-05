# language: en
@E47-5
Feature: Settings Kleia no longer reads
  The configuration is read strictly: an unknown key starts Kleia in safe
  mode. A setting an older version wrote, and that this version no longer
  uses, is not an error: Kleia ignores it, removes it from the file and
  tells the user once which settings it removed (ADR 0086).

  @E47-6
  Scenario: a web search set on SearXNG still loads, and the user is told
    Given an approved configuration file containing:
      """yaml
      version: 1
      modules:
        websearch:
          enabled: true
          config:
            provider: searxng
            searxng_url: http://localhost:8080
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "modules.websearch.config.provider: searxng, modules.websearch.config.searxng_url"
    And the configuration file does not contain the text "searxng"

  @F16-2
  Scenario: the settings of the bash, gh and pandoc tools load again and are kept
    The CLI runner and its programs are back (ADR 0099): these settings are
    no longer retired, so a configuration written before E47 loads with them
    as it did then.
    Given an approved configuration file containing:
      """yaml
      version: 1
      permissions:
        - pattern: "gh.*"
          level: confirm
      contamination:
        ignored_sources: [cli, web_search]
      modules:
        bash:
          enabled: true
          config:
            network: false
            unsandboxed: true
        gh:
          enabled: true
          config:
            repos: [acme/site]
        pandoc:
          enabled: false
        websearch:
          enabled: true
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the loaded configuration holds the module "bash" enabled
    And the loaded configuration holds the module "gh" enabled
    And the loaded configuration holds the module "pandoc" disabled
    And the loaded configuration no longer counts the source "cli" as tainting
    When the application removes the settings it no longer reads
    Then the user is told nothing
    And the configuration file contains the text "unsandboxed: true"
    And the configuration file contains the text "acme/site"
    And the configuration file contains the text "pandoc"
    And the configuration file contains the text "cli, web_search"
    And the configuration file contains the text "gh.*"

  Scenario: the user is told once
    Given an approved configuration file containing:
      """yaml
      version: 1
      modules:
        websearch:
          enabled: true
          config:
            searxng_url: http://localhost:8080
      """
    And the application loads the configuration
    And the application removes the settings it no longer reads
    When the application loads the configuration
    And the application removes the settings it no longer reads
    Then the user is told nothing

  Scenario: a value Kleia still reads is kept, and the user is told nothing
    Given an approved configuration file containing:
      """yaml
      version: 1
      modules:
        websearch:
          enabled: true
          config:
            provider: tavily
      """
    When the application loads the configuration
    And the application removes the settings it no longer reads
    Then the user is told nothing
    And the configuration file contains the text "provider: tavily"

  @E47-8
  Scenario: a configuration with installed plugins still loads, and the user is told
    Given an approved configuration file containing:
      """yaml
      version: 1
      language: fr
      plugins:
        echo:
          enabled: true
          capabilities: [network]
          accepted_key: MCowBQYDK2VwAyEA
      trusted_plugin_keys:
        - MCowBQYDK2VwAyEA
      contamination:
        ignored_sources: [plugin, web_search]
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "plugins, trusted_plugin_keys, contamination.ignored_sources: plugin"
    And the configuration file does not contain the text "plugin"
    And the configuration file contains the text "web_search"

  @E47-8
  Scenario: plugins were the only source that no longer marked a conversation
    Given an approved configuration file containing:
      """yaml
      version: 1
      contamination:
        ignored_sources:
          - plugin
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "contamination.ignored_sources: plugin"
    And the configuration file does not contain the text "plugin"

  @E47-11
  Scenario: a semantic index kept on the user's own Qdrant server becomes the one on this computer
    Given an approved configuration file containing:
      """yaml
      version: 1
      knowledge:
        store:
          kind: qdrant
          url: https://qdrant.example.com:6334
          api_key: provider/qdrant
          api_key_for: https://qdrant.example.com:6334
          collection: notes
          trusted: true
          consented_at: "2026-11-26T09:00:00Z"
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the semantic index is the one on this computer
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "knowledge.store.kind: qdrant, knowledge.store.url, knowledge.store.collection, knowledge.store.trusted, knowledge.store.api_key, knowledge.store.api_key_for"
    And the configuration file does not contain the text "qdrant"
    And the configuration file does not contain the text "store"

  @E47-11
  Scenario: the reference of a Qdrant key kept beside the index on this computer is removed
    Given an approved configuration file containing:
      """yaml
      version: 1
      knowledge:
        store:
          api_key: provider/qdrant
          api_key_for: https://qdrant.example.com:6334
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the semantic index is the one on this computer
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "knowledge.store.api_key, knowledge.store.api_key_for"
    And the configuration file does not contain the text "qdrant"

  @E47-11
  Scenario: the Kleia toolkit's index is kept, with its consent, and the user is told nothing
    Given an approved configuration file containing:
      """yaml
      version: 1
      knowledge:
        store:
          kind: kleia_toolkit
          consented_at: "2026-11-26T09:00:00Z"
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the semantic index is the Kleia toolkit's, consented on "2026-11-26T09:00:00Z"
    When the application removes the settings it no longer reads
    Then the user is told nothing
    And the configuration file contains the text "kind: kleia_toolkit"

  @E47-10
  Scenario: a routing table that sent documents to the Kleia toolkit still loads, and the toolkit keeps reading them
    Given an approved configuration file containing:
      """yaml
      version: 1
      documents:
        routes:
          pdf: [embedded, kleia_toolkit]
          office: [kleia_toolkit]
          image: []
          other: []
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the loaded configuration names "kleia_toolkit" as the reader of documents
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "documents.routes"
    And the configuration file does not contain the text "routes"
    And the configuration file contains the text "provider: kleia_toolkit"

  @E47-10
  Scenario: a routing table that did not send documents to the Kleia toolkit still loads, with no reader of documents
    Given an approved configuration file containing:
      """yaml
      version: 1
      documents:
        routes:
          pdf: [embedded]
          office: []
        consented:
          kleia_toolkit: 2026-11-26T09:00:00Z
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the loaded configuration names no one as the reader of documents
    And the loaded configuration records the consent to the module "kleia_toolkit" on "2026-11-26T09:00:00Z"
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "documents.routes"
    And the configuration file does not contain the text "routes"

  @F15-6
  Scenario: the switch of the command summaries is carried over to the light model
    Given an approved configuration file containing:
      """yaml
      version: 1
      explain_commands: false
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the loaded configuration holds the light model switch "command_summaries" set to false
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "explain_commands"
    And the configuration file does not contain the text "explain_commands"
    And the configuration file contains the text "command_summaries: false"

  @F15-6
  Scenario: the light model's switch, when written, wins over the old one
    Given an approved configuration file containing:
      """yaml
      version: 1
      light_model:
        command_summaries: true
      explain_commands: false
      """
    When the application loads the configuration
    Then the configuration loads without a problem
    And the loaded configuration holds the light model switch "command_summaries" set to true
    When the application removes the settings it no longer reads
    Then the user is told these settings were removed: "explain_commands"
    And the configuration file does not contain the text "explain_commands"
    And the configuration file contains the text "command_summaries: true"
