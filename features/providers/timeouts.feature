# language: en
Feature: A model that sends nothing in time is given up on
  Every model client (Claude and OpenAI-compatible) waits at most 10 seconds
  to reach the provider and 10 more to secure the connection, and at most
  120 seconds without receiving any data: before the
  first token as between two chunks of the answer. There is no overall
  limit: a long answer whose chunks keep coming is never cut. Both values
  are fixed, not a setting. A timeout reaches the interface as
  "model.unreachable" with "reason=timeout", and is never retried on its
  own: the user retries the failed turn.

  The scenarios shorten the time without data to a few hundred milliseconds;
  the provider is an in-memory transport, without network.

  @F1-3
  Scenario Outline: a provider that accepts the request then sends nothing is given up on
    Given the adapter configured for <provider>
    And the model client gives up after 200 milliseconds without data
    And the provider accepts the request then sends nothing
    When the user asks the model "Hi"
    Then the failure reaches the interface as "model.unreachable provider=<id> reason=timeout"
    And the adapter reports a permanent failure

    Examples:
      | provider   | id         |
      | Anthropic  | anthropic  |
      | OpenRouter | openrouter |
      | LM Studio  | lmstudio   |

  @F1-3
  Scenario Outline: an answer that stops in the middle is given up on, keeping what was streamed
    Given the adapter configured for <provider>
    And the model client gives up after 200 milliseconds without data
    And the provider sends one text chunk then stops
    When the user asks the model "Hi"
    Then the adapter streams the text "Hel" in 1 chunk
    And the failure reaches the interface as "model.unreachable provider=<id> reason=timeout"
    And the adapter reports a permanent failure

    Examples:
      | provider   | id         |
      | Anthropic  | anthropic  |
      | OpenRouter | openrouter |
      | LM Studio  | lmstudio   |

  @F1-3
  Scenario: a long answer whose chunks keep coming is never cut
    Given the adapter configured for LM Studio
    And the model client gives up after 300 milliseconds without data
    And the provider sends 8 chunks 75 milliseconds apart
    When the user asks the model "Hi"
    Then the adapter streams the text "12345678" in 8 chunks
    And the adapter's stream ends with "end of turn"

  @F1-3
  Scenario: a connection that times out is given up on at once, without retrying
    Given the adapter configured for LM Studio
    And connecting to the provider times out
    And retries limited to 4 attempts
    When the user asks the model "Hi"
    Then the failure reaches the interface as "model.unreachable provider=lmstudio reason=timeout"
    And the adapter reports a permanent failure
    And the provider received 1 request

  @F1-3
  Scenario: the waits of the model client are fixed
    When the application builds its model client
    Then a model client waits 10 seconds to connect and 120 seconds for data, with no overall limit
