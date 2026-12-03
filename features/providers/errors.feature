# language: en
Feature: A model failure names its cause
  When a model provider fails, the interface receives a code naming the cause
  and the provider (its id in the settings), never the provider's text: the
  key refused or missing, the provider unreachable, requests limited (with
  the delay the provider asked for, when it sent one), the conversation too
  long for the model, the model unknown. Any other failure stays
  "model.failed" and is written to the application log. The providers'
  error responses are replayed from testdata/errors/, written by hand from
  each provider's documentation.

  @F1-2
  Scenario Outline: a documented error of the provider reaches the interface as its cause
    Given the adapter configured for <provider>
    And the provider answers the recorded error "<response>"
    When the user asks the model "Hi"
    Then the failure reaches the interface as "<failure>"
    And the adapter reports a <kind> failure

    Examples:
      | provider   | response                                    | failure                                              | kind      |
      | Anthropic  | errors/unauthorized.cassette                | model.unauthorized provider=anthropic                | permanent |
      | Anthropic  | errors/permission.cassette                  | model.unauthorized provider=anthropic                | permanent |
      | Anthropic  | errors/not_found.cassette                   | model.not_found provider=anthropic                   | permanent |
      | Anthropic  | errors/rate_limited.cassette                | model.rate_limited provider=anthropic retry_after=30 | retryable |
      | Anthropic  | errors/context_too_long.cassette            | model.context_too_long provider=anthropic            | permanent |
      | Anthropic  | errors/overloaded.cassette                  | model.failed                                         | retryable |
      | OpenAI     | errors/openai_unauthorized.cassette         | model.unauthorized provider=openai                   | permanent |
      | OpenAI     | errors/openai_not_found.cassette            | model.not_found provider=openai                      | permanent |
      | OpenAI     | errors/openai_rate_limited.cassette         | model.rate_limited provider=openai                   | retryable |
      | OpenAI     | errors/openai_context_too_long.cassette     | model.context_too_long provider=openai               | permanent |
      | OpenAI     | errors/openai_quota.cassette                | model.failed                                         | retryable |
      | OpenRouter | errors/openrouter_unauthorized.cassette     | model.unauthorized provider=openrouter               | permanent |
      | OpenRouter | errors/openrouter_not_found.cassette        | model.not_found provider=openrouter                  | permanent |
      | OpenRouter | errors/openrouter_invalid_model.cassette    | model.not_found provider=openrouter                  | permanent |
      | OpenRouter | errors/openrouter_rate_limited.cassette     | model.rate_limited provider=openrouter               | retryable |
      | OpenRouter | errors/openrouter_context_too_long.cassette | model.context_too_long provider=openrouter           | permanent |
      | OpenRouter | errors/openrouter_credits.cassette          | model.failed                                         | permanent |
      | OpenRouter | errors/openrouter_moderation.cassette       | model.failed                                         | permanent |
      | LM Studio  | errors/lmstudio_unauthorized.cassette       | model.unauthorized provider=lmstudio                 | permanent |
      | LM Studio  | errors/lmstudio_not_found.cassette          | model.not_found provider=lmstudio                    | permanent |
      | LM Studio  | errors/lmstudio_context_too_long.cassette   | model.context_too_long provider=lmstudio             | permanent |
      | Ollama     | errors/ollama_not_found.cassette            | model.not_found provider=ollama                      | permanent |

  @F1-2
  Scenario Outline: a provider that cannot be reached is named
    Given the adapter configured for <provider>
    And the provider cannot be reached
    When the user asks the model "Hi"
    Then the failure reaches the interface as "model.unreachable provider=<id>"
    And the adapter reports a retryable failure

    Examples:
      | provider  | id        |
      | Anthropic | anthropic |
      | LM Studio | lmstudio  |
      | Ollama    | ollama    |

  @F1-2
  Scenario Outline: a key missing from the keychain is a refused key, and nothing is sent
    Given the adapter configured for <provider>
    And no key is saved in the keychain
    When the user asks the model "Hi"
    Then the failure reaches the interface as "model.unauthorized provider=<id>"
    And the provider received 0 requests

    Examples:
      | provider   | id         |
      | Anthropic  | anthropic  |
      | OpenAI     | openai     |
      | OpenRouter | openrouter |

  @F1-2
  Scenario: a failure without a named cause is "model.failed" and is logged
    Given the application log records every level
    And the adapter configured for Anthropic
    And the provider answers the recorded error "errors/overloaded.cassette"
    When the user asks the model "Hi"
    Then the failure reaches the interface as "model.failed"
    And the application log holds the error "model error"

  @F1-2
  Scenario: a failure with a named cause is not logged
    Given the application log records every level
    And the adapter configured for Anthropic
    And the provider answers the recorded error "errors/unauthorized.cassette"
    When the user asks the model "Hi"
    Then the failure reaches the interface as "model.unauthorized provider=anthropic"
    And the application log does not hold the error "model error"
