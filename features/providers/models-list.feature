# language: en
@E7-9
Feature: The models of a provider are read from its server
  The user picks the models of a provider from what its server offers,
  never by typing a name. A server that cannot list them answers with an
  error code, and the first models picked become the default model, so a
  provider listed earlier, Anthropic without models, never answers instead.

  Background:
    Given an Ollama server offering "qwen2.5:7b" and the embedding model "nomic-embed-text:latest"

  Scenario: the chat models of the server are listed, the embedders left out
    When the settings list the models of "ollama"
    Then the models listed are "qwen2.5:7b"

  Scenario: the first models picked become the default, ahead of Anthropic
    Given an Anthropic key is saved and no default model is set
    When the user picks "qwen2.5:7b" for "ollama"
    Then a new conversation uses "ollama" with "qwen2.5:7b"
    And the settings show the default model "ollama/qwen2.5:7b"

  Scenario: a server out of reach answers with its code
    Given the Ollama server is stopped
    When the settings list the models of "ollama"
    Then the listing fails with the error code "settings.provider_unreachable"

  Scenario: a provider whose key is missing is not asked
    When the settings list the models of "openrouter"
    Then the listing fails with the error code "settings.provider_key_missing"

  Scenario: a conversation started on a model no longer offered continues with the default model
    Given a conversation started on "anthropic" with "claude-opus-5-5"
    And an Anthropic key is saved and no default model is set
    When the user picks "qwen2.5:7b" for "ollama"
    Then the conversation continues with "ollama" and "qwen2.5:7b"
