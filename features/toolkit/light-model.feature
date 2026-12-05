# language: en
@F15-3
Feature: The light model on the Kleia toolkit gateway
  The Kleia toolkit serves the light model of the micro-features (ADR
  0098): Qwen3 4B in llama-server, behind the gateway's
  LightModel.Complete, a system prompt and messages in, text out, no
  tools, no streaming. The gateway advertises it in Toolkit.Info only when
  its upstream is configured (KLEIA_TOOLKIT_LIGHT_MODEL_URL). It enforces
  the caps whatever the client does: an input over 2,000 tokens (estimated
  as the desktop cuts it, 4 bytes a token) is refused with
  light_model.input_too_long, the answer is capped at 150 tokens; each key
  makes at most KLEIA_TOOLKIT_LIGHT_MODEL_RATE calls a minute (30 by
  default), the next refused with light_model.rate_limited. It logs no
  prompt and no answer. On the desktop, the light model helper (F15-2)
  reaches it through the gateway client when the toolkit is the light
  model in force.

  The scenarios run the real gateway core and gRPC server on an in-memory
  listener, reached by the desktop's gateway client; the llama-server
  upstream is a scripted fake model. No network.

  Scenario: the gateway advertises the light model only when its upstream is configured
    Given a toolkit gateway with no light model upstream
    Then its Toolkit.Info does not list the light model
    Given a toolkit gateway with a light model upstream answering "A title"
    Then its Toolkit.Info lists the light model

  Scenario: an input over 2,000 tokens is refused before the upstream
    Given a toolkit gateway with a light model upstream answering "A title"
    When the desktop asks the toolkit's light model with a message of 8004 characters
    Then the toolkit's light model fails with the code "light_model.input_too_long" and the limit 2000
    And the light model upstream received no request
    When the desktop asks the toolkit's light model with a message of 7984 characters
    Then the toolkit's light model answers "A title"

  Scenario: the answer is capped at 150 tokens whatever the client asks
    Given a toolkit gateway with a light model upstream answering "A title"
    When the desktop asks the toolkit's light model for an answer of 4000 tokens
    Then the toolkit's light model answers "A title"
    And the light model upstream received 1 request, capped at 150 tokens, with thinking off and no tools

  Scenario: a key over its rate is refused with a code
    Given a toolkit gateway with a light model upstream answering "A title", at 2 calls a minute
    When the desktop asks the toolkit's light model 3 times
    Then the first 2 calls are answered
    And the third fails with the code "light_model.rate_limited" and a delay to wait
    And the light model upstream received 2 requests

  Scenario: the gateway logs neither the prompt nor the answer
    Given the gateway's log is captured
    And a toolkit gateway with a light model upstream answering "The confidential answer"
    When the desktop asks the toolkit's light model about "the confidential prompt"
    Then the toolkit's light model answers "The confidential answer"
    And the gateway's log records the call's token counts
    And the gateway's log holds neither "confidential prompt" nor "confidential answer"

  Scenario: the light model helper reaches the toolkit's light model end to end
    Given a toolkit gateway with a light model upstream answering "Shall I draft the reply?"
    And the desktop uses that toolkit for transcription, with no light model chosen
    When a micro-feature asks the light model for "suggestions" through the desktop's helper
    Then the micro-feature gets the toolkit's answer "Shall I draft the reply?"
    And the usage of "kleia_toolkit" "qwen3-4b" is recorded once with no conversation
