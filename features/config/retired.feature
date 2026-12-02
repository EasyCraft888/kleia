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
