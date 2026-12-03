# language: en
@E7-9
Feature: The models of a provider are picked from its server
  The models offered in the selector are read from the provider's server by
  its connection test, never typed: the user ticks the ones to enable. A
  server that cannot list them says why, and its "Test" button asks it
  again; a saved model the server no longer offers stays listed, flagged,
  so it can be unticked.

  Scenario: the models of the server are listed and a ticked one is saved
    Given the server of "ollama" offers "llama3.2:3b, qwen2.5:7b"
    When I open the providers and models
    Then the card "Ollama" lists "llama3.2:3b, qwen2.5:7b"
    And there is no field to type a model name in "Ollama"
    When I tick "qwen2.5:7b" in "Ollama"
    Then the models of "ollama" are saved as "qwen2.5:7b"

  Scenario: a saved model the server no longer offers is flagged and can be unticked
    Given the server of "ollama" offers "qwen2.5:7b"
    And "ollama" has the saved models "qwen2.5, qwen2.5:7b"
    When I open the providers and models
    Then "qwen2.5" is flagged "Not on the server" in "Ollama"
    When I untick "qwen2.5" in "Ollama"
    Then the models of "ollama" are saved as "qwen2.5:7b"

  Scenario: a server out of reach says why and can be asked again
    Given the server of "ollama" is out of reach
    When I open the providers and models
    Then the card "Ollama" shows "Ollama could not be reached: check your connection, or that its server is running."
    Given the server of "ollama" offers "qwen2.5:7b"
    When I test "Ollama" again
    Then the card "Ollama" lists "qwen2.5:7b"

  Scenario: a provider without a key is not asked
    Given "anthropic" has no key
    When I open the providers and models
    Then the card "Anthropic" shows "Save an API key to list the models of this provider."
    And the server of "anthropic" was not asked
