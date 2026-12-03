# language: en
Feature: A failed answer can be retried
  An answer that failed keeps its error under it, also once the conversation
  is reopened. The last one offers to resume where it stopped: "Retry" after
  an error or a stop, "Continue" after the turn limit. An older failed answer
  stays shown, with nothing to resume.

  A model failure names its cause and its provider. A refused key or an
  unknown model cannot pass by retrying: the answer links to the provider
  settings instead of offering "Retry". Nothing is ever retried without the
  user's click.

  @F1-1
  Scenario: a reopened failed answer shows its error and offers to retry
    Given a conversation whose last answer failed with the error code "model.failed"
    When the conversation is opened
    Then the message "The model provider returned an error." is shown under the answer
    And a "Retry" button is shown

  @F1-1
  Scenario: Retry resumes the failed answer, which is written again
    Given a conversation whose last answer failed with the error code "model.failed"
    And the conversation is opened
    When I click "Retry"
    Then the conversation is resumed
    And the message "The model provider returned an error." is no longer shown
    And a "Stop" button is shown

  @F1-1
  Scenario: after the turn limit, the action reads "Continue"
    Given a conversation whose last answer failed with the error code "agent.turn_limit" and "max" = "20"
    When the conversation is opened
    Then the message "The assistant stopped after 20 steps without a final answer." is shown under the answer
    And a "Continue" button is shown
    And no "Retry" button is shown

  @F1-1
  Scenario: a stopped answer reads "Stopped." and offers to retry
    Given a conversation whose last answer failed with the error code "cancelled"
    When the conversation is opened
    Then the message "Stopped." is shown under the answer
    And a "Retry" button is shown

  @F1-1
  Scenario: an older failed answer offers nothing to resume
    Given a conversation whose first answer failed with the error code "model.failed", then answered "Here is your week."
    When the conversation is opened
    Then the message "The model provider returned an error." is shown under the answer
    And neither a "Retry" nor a "Continue" button is shown

  @F1-2
  Scenario: a refused key links to the provider settings instead of offering to retry
    Given a conversation whose last answer failed with the error code "model.unauthorized" and the params "provider=anthropic"
    And the app can open the settings
    And the conversation is opened
    When I click "Open Settings › Providers and models"
    Then the settings open at "providers"
    And the message "Anthropic refused the API key, or no key is saved." is shown under the answer
    And no "Retry" button is shown

  @F1-2
  Scenario: an unknown model links to the provider settings instead of offering to retry
    Given a conversation whose last answer failed with the error code "model.not_found" and the params "provider=ollama"
    And the app can open the settings
    When the conversation is opened
    Then the message "Ollama does not know this model, or its address is wrong." is shown under the answer
    And an "Open Settings › Providers and models" button is shown
    And no "Retry" button is shown

  @F1-2
  Scenario Outline: a cause that may pass offers to retry
    Given a conversation whose last answer failed with the error code "<code>" and the params "<params>"
    When the conversation is opened
    Then the message "<message>" is shown under the answer
    And a "Retry" button is shown

    Examples:
      | code                   | params                             | message                                                                                                                                                       |
      | model.unreachable      | provider=lmstudio                  | LM Studio could not be reached: check your connection, or that its server is running.                                                                        |
      | model.rate_limited     | provider=anthropic, retry_after=30 | Anthropic is limiting requests: it asked to wait 30 seconds.                                                                                                  |
      | model.rate_limited     | provider=openai                    | OpenAI is limiting requests: wait a moment, then retry.                                                                                                       |
      | model.context_too_long | provider=openrouter                | The conversation is too long for this model of OpenRouter: remove attachments, start a new conversation or choose a model with a larger context.             |

  @F1-2
  Scenario: a rate-limited answer is retried only when the user clicks "Retry"
    Given a conversation whose last answer failed with the error code "model.rate_limited" and the params "provider=anthropic, retry_after=1"
    And the conversation is opened
    And nothing was resumed on its own
    When I click "Retry"
    Then the conversation is resumed once

  @F1-3
  Scenario: an answer that timed out says the provider did not answer in time and offers to retry
    Given a conversation whose last answer failed with the error code "model.unreachable" and the params "provider=lmstudio, reason=timeout"
    When the conversation is opened
    Then the message "LM Studio did not answer in time: check your connection, or that its server is running, then retry." is shown under the answer
    And a "Retry" button is shown
