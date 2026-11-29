# language: en
@E38-21
Feature: The Kleia toolkit in the settings
  The section "Kleia toolkit" holds the toolkit's address, empty for the
  default one, and whether it is trusted. Its status line tells whether
  the toolkit answers its health route: the section shows and saves at
  once, the probe answering later; it also tells a toolkit that refuses
  the API key (E45-2), and a toolkit older than the API revision this
  Kleia needs, with its version, that revision and a link to the update
  instructions of the user guide (E45-6). The key is typed in the section, saved with the
  address, never shown back, and can be cleared. Saving an address off this computer,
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

  @E45-5
  Scenario: the embeddings and the index of the semantic search are one capability of the consent
    Given the toolkit is used by "embedding" and "vector_store"
    When I open the section "Kleia toolkit"
    And I type the address "https://toolkit.example.com" and click "Save"
    Then the dialog "Send your content to toolkit.example.com?" names "Semantic search (embeddings and index)" once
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
    And no model can be typed: the toolkit's server chooses it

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

  @E45-2
  Scenario: a toolkit that refuses the key is told so
    Given the toolkit answers but refuses the key
    When I open the section "Kleia toolkit"
    Then the status says "The toolkit answers but refused the key: type its API key and save."

  @E45-2
  Scenario: a key typed is saved with the address
    When I open the section "Kleia toolkit"
    Then the key field is empty and says no key is saved
    When I type the key "kleia-toolkit-key" and click "Save"
    Then no dialog asks for a consent
    And the toolkit is saved at its address with the key "kleia-toolkit-key"

  @E45-2
  Scenario: a saved key is shown as saved and can be cleared
    Given a key is saved for the toolkit's address
    When I open the section "Kleia toolkit"
    Then the section says "A key is saved for this address. Type another one to replace it."
    When I click "Clear the key"
    Then the toolkit key is cleared, the address kept

  @E45-2
  Scenario: a key for an http address off this computer is refused under the address
    Given the backend refuses the toolkit address with "settings.insecure_transport"
    When I open the section "Kleia toolkit"
    And I type the address "http://192.168.1.10:8765" and the key "kleia-toolkit-key", and click "Save"
    Then the address field is followed by "Use https:// to send an API key: over http, a key goes to this computer only."

  @E45-2
  Scenario: a new key alone for a toolkit off this computer asks no consent
    Given the toolkit at "https://toolkit.example.com" is used by "transcription"
    When I open the section "Kleia toolkit"
    And I type the key "kleia-toolkit-key" and click "Save"
    Then no dialog asks for a consent
    And the toolkit is saved at "https://toolkit.example.com" with the key "kleia-toolkit-key"

  @E45-6
  Scenario: an outdated toolkit is told so, with its version, the revision needed and how to update it
    Given the toolkit "0.0.0-old" is older than the API revision 1 this Kleia needs
    When I open the section "Kleia toolkit" with the user guide at hand
    Then the status says "Your Kleia toolkit is out of date: update it."
    And the section says "Toolkit version 0.0.0-old; this version of Kleia needs API revision 1 or later."
    When I click "How to update the toolkit"
    Then the user guide opens at "toolkit#update-the-toolkit"

  @E45-6
  Scenario: an outdated toolkit that reports no version names the revision alone
    Given a toolkit that reports no version is older than the API revision 1 this Kleia needs
    When I open the section "Kleia toolkit"
    Then the section says "This version of Kleia needs API revision 1 or later."
