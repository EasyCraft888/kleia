# language: en
Feature: Testing the connection to a model provider
  The connection test lists the models the provider's server offers: no
  model is asked anything, so no token is spent. A failed test names its
  cause with the codes of a model failure (the key refused or missing, the
  server out of reach, a ticked model the server does not offer) and the
  provider. The settings show the last result and when it ran, never an
  assumed "Connected"; the result is kept for the session only, and
  dropped when the provider's address or key changes. Saving a key tests
  it; removing a key deletes it from the keychain. The servers of these
  scenarios are fakes on this computer.

  Background:
    Given an Ollama server offering "qwen2.5:7b" and the embedding model "nomic-embed-text:latest"
    And an OpenAI-compatible server offering "gpt-5.1" to the key "good-key" only

  @F1-4
  Scenario: the test lists the chat models of the provider without asking a model
    When the user tests the connection to "ollama"
    Then the test passes with the models "qwen2.5:7b"
    And the Ollama server was only asked for its models

  @F1-4
  Scenario Outline: a failed test names its cause and the provider
    Given <situation>
    When the user tests the connection to "<provider>"
    Then the test fails with "<failure>"
    And the test lists the models "<models>"

    Examples:
      | situation                                                    | provider | failure                            | models     |
      | the Ollama server is stopped                                 | ollama   | model.unreachable provider=ollama  |            |
      | "openai" answers at that server with the key "bad-key"       | openai   | model.unauthorized provider=openai |            |
      | "ollama" has the ticked models "qwen2.5:7b, llama9"          | ollama   | model.not_found provider=ollama    | qwen2.5:7b |

  @F1-4
  Scenario: a provider without a key fails the test without being asked
    Given "openrouter" answers at that server with no key
    When the user tests the connection to "openrouter"
    Then the test fails with "model.unauthorized provider=openrouter"
    And the OpenAI-compatible server was not asked

  @F1-4
  Scenario: the settings show the last test and when it ran, and nothing before
    When the user tests the connection to "ollama"
    Then the settings show a passing last test of "ollama" with the models "qwen2.5:7b", run during the test
    And the settings show no last test of "lmstudio"

  @F1-4
  Scenario: unticking the model the server lacks passes the test without asking it again
    Given "ollama" has the ticked models "qwen2.5:7b, llama9"
    And the connection to "ollama" was tested
    When the user picks "qwen2.5:7b" for "ollama"
    Then the settings show a passing last test of "ollama" with the models "qwen2.5:7b"
    And the Ollama server was not asked again

  @F1-4
  Scenario: saving a key the provider accepts confirms it with a passing test
    Given "openai" answers at that server with no key
    When the user saves the key "good-key" for the provider "openai"
    Then the save returns a passing test with the models "gpt-5.1"
    And the keychain holds "good-key" for "openai"

  @F1-4
  Scenario: saving a key the provider refuses keeps it and says so
    Given "openai" answers at that server with no key
    When the user saves the key "bad-key" for the provider "openai"
    Then the save returns a failed test with "model.unauthorized provider=openai"
    And the keychain holds "bad-key" for "openai"
    And the settings show a failed last test of "openai" with "model.unauthorized provider=openai"

  @F1-4
  Scenario: changing the address of a provider drops its last test
    Given the connection to "ollama" was tested
    When the user moves "ollama" to the address of the OpenAI-compatible server
    Then the settings show no last test of "ollama"

  @F1-4
  Scenario: removing a key deletes it from the keychain and keeps the ticked models
    Given "openai" answers at that server with the key "good-key"
    And "openai" has the ticked models "gpt-5.1"
    And the connection to "openai" was tested
    When the user removes the key of "openai"
    Then the keychain holds no key for "openai"
    And the settings show no key for "openai"
    And the settings keep the ticked models "gpt-5.1" for "openai"
    And the settings show no last test of "openai"

  @F1-4
  Scenario: removing a key already removed succeeds
    Given "openai" answers at that server with the key "good-key"
    And the key of "openai" was removed
    When the user removes the key of "openai"
    Then the removal succeeds

  @F1-4
  Scenario: the last test is not kept after quitting
    Given the connection to "ollama" was tested
    When the application starts again on the same configuration file
    Then the settings show no last test of "ollama"
    And the configuration file holds no test result
