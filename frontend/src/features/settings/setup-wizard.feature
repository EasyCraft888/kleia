# language: en
@E38-15
Feature: The setup wizard
  The setup wizard asks first for the conversation model, in the providers
  form of the settings: the user's own provider and key. Its second step
  chooses who transcribes, reads documents and computes the embeddings:
  the Kleia toolkit is preselected for the three when it answers its health
  route; otherwise the step points to the "Self-hosted toolkit" page of the
  user guide and preselects nothing. Each capability may take a provider
  already configured, or be skipped: it then stays not configured. The
  vector store is not offered: it stays the local index.

  The first step goes on only once the provider of the default model passed
  its connection test (its card has a "Test" button); "Set up later" is the
  only way on without it.

  Each choice is saved by the service of its settings section; a choice
  whose content leaves this computer first shows its consent. Finishing the setup
  or setting it up later records it as completed. The services of these
  scenarios are fakes.

  Scenario: the first step is the providers form of the settings
    When the setup wizard opens
    Then it shows "Step 1 of 2" and the title "Your conversation model"
    And it lists the provider "Anthropic" with its API key field
    When I type the key "sk-ant-test-key" for "Anthropic" and save it
    Then the key is saved for "anthropic" by the settings service

  Scenario: setting it up later saves nothing and records it as completed
    When the setup wizard opens
    And I click "Set up later"
    Then the setup is recorded as completed
    And the wizard is done
    And no capability choice is saved

  Scenario: the Kleia toolkit is preselected for the three capabilities when it answers
    Given the Kleia toolkit answers on this computer
    When the setup wizard opens and I click "Next"
    Then the status says "The Kleia toolkit answers"
    And "Transcription", "Documents" and "Semantic search" show "Kleia toolkit"
    And the step says that the semantic index stays on this computer
    When I click "Finish"
    Then no dialog asks for a consent
    And the transcription is saved with the provider "kleia_toolkit" and no model
    And the documents are saved with the reader "kleia_toolkit"
    And the embedder is tested then saved with the provider "kleia_toolkit", no model and 8 dimensions
    And no vector store is saved
    And the setup is recorded as completed
    And the wizard is done

  Scenario: a toolkit that does not answer links to the user guide and preselects nothing
    Given the Kleia toolkit does not answer
    When the setup wizard opens and I click "Next"
    Then the status says "The Kleia toolkit does not answer"
    And "Transcription", "Documents" and "Semantic search" show "Skip: not configured"
    When I click "Read “Self-hosted toolkit”"
    Then the user guide opens on the page "toolkit"
    When I click "Finish"
    Then no capability choice is saved
    And the setup is recorded as completed

  Scenario: a capability skipped stays not configured while the others take the toolkit
    Given the Kleia toolkit answers on this computer
    When the setup wizard opens and I click "Next"
    And I choose "Skip: not configured" for "Semantic search"
    And I click "Finish"
    Then the transcription is saved with the provider "kleia_toolkit" and no model
    And the documents are saved with the reader "kleia_toolkit"
    And no embedder is saved
    And the setup is recorded as completed

  @F15-2
  Scenario: the light model follows the Kleia toolkit chosen for the other capabilities
    Given the Kleia toolkit answers on this computer
    And the Kleia toolkit advertises a light model
    When the setup wizard opens and I click "Next"
    Then "Light model" shows "Kleia toolkit"
    When I click "Finish"
    Then the setup is recorded as completed
    And no light model choice is saved

  @F15-2
  Scenario: without the toolkit, the light model takes a provider and its model
    Given the Kleia toolkit does not answer
    When the setup wizard opens and I click "Next"
    Then "Light model" shows "Skip: not configured"
    When I choose "openai" for "Light model" with the model "gpt-4o-mini"
    And I click "Finish"
    Then no dialog asks for a consent
    And the light model is saved with the provider "openai" and the model "gpt-4o-mini"
    And the setup is recorded as completed

  Scenario: a third-party provider shows its consent before anything is saved
    Given the Kleia toolkit answers on this computer
    When the setup wizard opens and I click "Next"
    And I choose "openai" for "Transcription" with the model "whisper-1"
    And I click "Finish"
    Then the dialog "Content leaves this computer" shows the consent "The sound of your recordings and of your dictation is sent to openai."
    And no capability choice is saved
    When I click "Send and finish" in the dialog
    Then the transcription is saved with the provider "openai" and the model "whisper-1"
    And the setup is recorded as completed

  Scenario: cancelling the consent saves nothing and keeps the wizard open
    Given the Kleia toolkit does not answer
    When the setup wizard opens and I click "Next"
    And I choose "openai" for "Semantic search" with the model "text-embedding-3-small"
    And I click "Finish"
    And I click "Cancel" in the dialog
    Then no capability choice is saved
    And the setup is not recorded as completed

  Scenario: a Kleia toolkit on another computer is consented to for the documents before the choice is saved
    Given the Kleia toolkit does not answer
    And the Kleia toolkit is on another computer for the documents
    When the setup wizard opens and I click "Next"
    And I choose "Kleia toolkit" for "Documents"
    And I click "Finish"
    Then the dialog "Content leaves this computer" shows the consent "Every document you attach, those the assistant reads and those of your indexed folders will be sent to the Kleia toolkit, outside this computer, so that it reads their text. You are asked once."
    When I click "Send and finish" in the dialog
    Then the consent to the Kleia toolkit is recorded, then the documents are saved with the reader "kleia_toolkit"

  Scenario: a refused choice shows its translated code and does not complete the setup
    Given the Kleia toolkit does not answer
    And the transcription service refuses the choice with "settings.unknown_provider" for "openai"
    When the setup wizard opens and I click "Next"
    And I choose "openai" for "Transcription" with the model "whisper-1"
    And I click "Finish"
    And I click "Send and finish" in the dialog
    Then the wizard shows "The provider “openai” is not configured."
    And the setup is not recorded as completed

  Scenario: the wizard speaks French
    Given the Kleia toolkit answers on this computer
    When the setup wizard opens in French
    Then it shows "Étape 1 sur 2" and the title "Votre modèle de conversation"

  @F1-4
  Scenario: Next waits for a passing test of the provider of the default model
    Given the default model "ollama/qwen2.5:7b", whose provider failed its last test
    When the setup wizard opens
    Then "Next" is disabled and says "Test the provider of your model to go on, or set it up later."

  @F1-4
  Scenario: testing the provider in the wizard lets the user go on
    Given the default model "ollama/qwen2.5:7b", whose provider failed its last test
    And the next test of "ollama" passes
    When the setup wizard opens and I click "Test" in the card "Ollama"
    Then the settings service tested "ollama" once
    And "Next" is enabled

  @F1-4
  Scenario: "Set up later" goes on without a passing test
    Given the default model "ollama/qwen2.5:7b", whose provider failed its last test
    When the setup wizard opens and I click "Set up later"
    Then the setup is recorded as completed
    And the wizard is done
    And no connection test was run

  Scenario: the settings reopen the wizard
    When I open the settings section "General"
    And I click "Open the setup wizard"
    Then the settings ask to open the setup wizard
