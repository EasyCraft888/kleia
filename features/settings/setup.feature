# language: en
@E38-15
Feature: Whether the setup wizard opens at startup
  At startup Kleia asks the setup service whether the setup wizard opens
  (ADR 0057, ADR 0065): it opens when no model is configured to chat with,
  or when transcription, document analysis or embedding has no provider,
  and the user never went through it. Going through it to the end, choices
  skipped or not, is recorded, dated, in the configuration file: the wizard
  then never opens on its own again; the settings can still reopen it.

  The wizard saves each choice through the services of the settings
  sections, so the validation, the consents and the log lines are those of
  the settings. The vector store is not one of its steps: it stays the
  local index.

  The scenarios drive the Wails services on a real configuration file.

  Background:
    Given the setup over a configuration file, the clock reading "2026-11-26T09:00:00Z"

  Scenario: an empty configuration opens the wizard
    When Kleia starts
    Then the setup wizard opens
    And the setup lacks "llm, transcription, document_analysis, embedding"

  Scenario: a model to chat with but no capability still opens the wizard
    Given a local model provider "lmstudio" with the model "qwen"
    When Kleia starts
    Then the setup wizard opens
    And the setup lacks "transcription, document_analysis, embedding"

  Scenario Outline: one capability with no provider is enough to open the wizard
    Given a local model provider "lmstudio" with the model "qwen"
    And every capability uses the Kleia toolkit but <capability>
    When Kleia starts
    Then the setup wizard opens
    And the setup lacks "<capability>"

    Examples:
      | capability        |
      | transcription     |
      | document_analysis |
      | embedding         |

  Scenario: the wizard does not open once everything is set
    Given a local model provider "lmstudio" with the model "qwen"
    And every capability uses the Kleia toolkit
    When Kleia starts
    Then the setup wizard does not open
    And the setup lacks nothing

  Scenario: going through the wizard, every step skipped, is recorded and the wizard never opens again
    Given the application log is captured
    When the user finishes the setup wizard
    Then the configuration file records the setup completed at "2026-11-26T09:00:00Z"
    And the application log records the setup completed, still lacking "llm, transcription, document_analysis, embedding"
    When Kleia starts again on the same configuration file
    Then the setup wizard does not open
    And the setup is marked completed
    And the setup lacks "llm, transcription, document_analysis, embedding"

  Scenario: the choices of the wizard are saved by the services of the settings
    Given a local model provider "lmstudio" with the model "qwen"
    And the application log is captured
    When the wizard saves the Kleia toolkit for transcription, document analysis and embedding
    And the user finishes the setup wizard
    Then the configuration file holds the Kleia toolkit for transcription, every document type and embedding, with no consent
    And the application log records one provider change to "kleia_toolkit" for "transcription" and "embedding"
    And the application log records 1 document analysis change, from "" to "pdf=kleia_toolkit image=kleia_toolkit office=kleia_toolkit ebook=kleia_toolkit other=kleia_toolkit"
    And the configuration file holds no vector store: the index stays local
    When Kleia starts again on the same configuration file
    Then the setup wizard does not open
    And the setup lacks nothing
