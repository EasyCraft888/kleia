# language: en
@E20-4
Feature: Choosing the sandboxed local model
  The sandboxed model is offered in the model selector only once the backend
  lists it, under its own name. A marker tells that this model cannot open a
  connection of its own: it never claims that nothing leaves the machine.
  Moving a conversation from this model to a remote one asks first, once.
  LM Studio and Ollama are labelled as not sandboxed.

  Background:
    Given the models of the sandboxed provider, LM Studio, Ollama, Anthropic, OpenAI and OpenRouter

  Scenario: the sandboxed model is offered under its file name and does not change the default
    Given the conversation uses "claude-sonnet-5-5"
    When I open the model selector
    Then the group "Sandboxed local model" offers "qwen3.gguf"
    When I choose "qwen3.gguf" in the model selector
    Then the conversation is switched to "sandboxed" / "qwen3.gguf"
    And the default model is not changed

  Scenario Outline: the marker of the sandboxed model is neither Local nor Remote
    Given the conversation uses "qwen3.gguf"
    When the header is shown in "<locale>"
    Then the selector shows "qwen3.gguf" with the tag "<tag>"
    And the tag does not say "<local>", "<remote>" or that nothing leaves the machine

    Examples:
      | locale | tag                                   | local | remote  |
      | en     | Sandboxed · no connection of its own  | Local | Remote  |
      | fr     | Isolé · aucune connexion propre       | Local | Distant |

  Scenario: LM Studio and Ollama are labelled as not sandboxed in the selector
    Given the conversation uses "claude-sonnet-5-5"
    When I open the model selector
    Then the group "LM Studio · not sandboxed" offers "qwen3-32b"
    And the group "Ollama · not sandboxed" offers "llama3.2"
    And no model other than "qwen3.gguf" carries the sandboxed marker

  Scenario Outline: leaving the sandboxed model for a remote one asks for confirmation
    Given the conversation uses "qwen3.gguf"
    When I choose "<model>" in the model selector
    Then a confirmation asks to send this conversation to "<provider>"
    And the conversation is not switched

    Examples:
      | model             | provider   |
      | claude-sonnet-5-5 | Anthropic  |
      | gpt-5             | OpenAI     |
      | deepseek-chat     | OpenRouter |

  Scenario: confirming sends the conversation to the remote model, once
    Given the conversation uses "qwen3.gguf"
    And I chose "claude-sonnet-5-5" in the model selector
    When I confirm sending the conversation to "Anthropic"
    Then the conversation is switched to "anthropic" / "claude-sonnet-5-5"
    And no other confirmation is asked

  Scenario: cancelling keeps the sandboxed model
    Given the conversation uses "qwen3.gguf"
    And I chose "claude-sonnet-5-5" in the model selector
    When I cancel the confirmation
    Then the conversation is not switched
    And the selector shows "qwen3.gguf" with the tag "Sandboxed · no connection of its own"

  Scenario Outline: leaving the sandboxed model for a local one needs no confirmation
    Given the conversation uses "qwen3.gguf"
    When I choose "<model>" in the model selector
    Then the conversation is switched to "<provider>" / "<model>"
    And no confirmation is asked

    Examples:
      | model     | provider |
      | qwen3-32b | lmstudio |
      | llama3.2  | ollama   |
