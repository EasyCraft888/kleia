# language: en
@E38-21
Feature: The Kleia toolkit in the settings
  The section "Kleia toolkit" holds the toolkit's address, empty for the
  default one, and whether it is trusted. Its status line tells whether
  the toolkit answers its health route: the section shows and saves at
  once, the probe answering later. Saving an address off this computer,
  not trusted, while capabilities use the toolkit first asks one consent
  that names them; the backend records it for each. The Transcription and
  Semantic search sections offer the toolkit under its translated name,
  with no model needed. The services of these scenarios are fakes.

  Scenario: the section shows the default address and checks the toolkit without waiting for it
    Given the toolkit's health probe has not answered yet
    When I open the section "Kleia toolkit"
    Then the address field is empty, with "http://127.0.0.1:8765" as placeholder
    And the status says "Checking whether the toolkit answers…"
    And the toolkit is not marked trusted
    When the toolkit's health probe answers that the toolkit answers
    Then the status says "The toolkit answers."

  Scenario: a toolkit that does not answer is told so
    Given the toolkit does not answer its health route
    When I open the section "Kleia toolkit"
    Then the status says "The toolkit does not answer: check that it is running and its address."

  Scenario: an address on this computer is saved with no question
    Given the toolkit is used by "transcription" and "embedding"
    When I open the section "Kleia toolkit"
    And I type the address "http://localhost:9000" and click "Save"
    Then no dialog asks for a consent
    And the toolkit is saved at "http://localhost:9000", not trusted, without consent

  Scenario: an address off this computer asks one consent naming the capabilities using the toolkit
    Given the toolkit is used by "transcription" and "embedding"
    When I open the section "Kleia toolkit"
    And I type the address "https://toolkit.example.com" and click "Save"
    Then the dialog "Send your content to toolkit.example.com?" names "Transcription, Semantic search"
    And the toolkit is not saved
    When I click "Send to this toolkit" in the dialog
    Then the toolkit is saved at "https://toolkit.example.com", not trusted, with consent

  Scenario: cancelling the consent saves nothing
    Given the toolkit is used by "document_analysis"
    When I open the section "Kleia toolkit"
    And I type the address "https://toolkit.example.com" and click "Save"
    And I click "Cancel" in the dialog
    Then the toolkit is not saved

  Scenario: a trusted address off this computer asks no consent
    Given the toolkit is used by "transcription" and "embedding"
    When I open the section "Kleia toolkit"
    And I type the address "https://toolkit.example.com", tick "Trusted toolkit" and click "Save"
    Then no dialog asks for a consent
    And the toolkit is saved at "https://toolkit.example.com", trusted, without consent

  Scenario: a refused address shows the translated code
    Given the backend refuses the toolkit address with "settings.invalid_url"
    When I open the section "Kleia toolkit"
    And I type the address "ftp://toolkit.example.com" and click "Save"
    Then the section shows "The address is not a valid http or https URL."

  Scenario: transcription chooses the Kleia toolkit with no model
    Given the transcription section offers the Kleia toolkit on this computer
    When I open the section "Transcription"
    And I choose "Kleia toolkit" as the transcription provider and click "Save"
    Then no dialog asks for a consent
    And the transcription is saved with the provider "kleia_toolkit" and no model

  Scenario: transcription on a toolkit off this computer asks the consent under the toolkit's name
    Given the transcription section offers the Kleia toolkit on another computer
    When I open the section "Transcription"
    And I choose "Kleia toolkit" as the transcription provider and click "Save"
    Then the dialog "Send your recordings to Kleia toolkit?" asks for the consent
    When I click "Send to Kleia toolkit" in the dialog
    Then the transcription is saved with the provider "kleia_toolkit" and no model

  Scenario: semantic search chooses the Kleia toolkit with no model
    Given the semantic search section offers the Kleia toolkit on this computer
    When I open the section "Semantic search"
    And I choose the embedding provider "Kleia toolkit" with 8 dimensions and confirm the change
    Then the embedder is saved with the provider "kleia_toolkit", no model and 8 dimensions
