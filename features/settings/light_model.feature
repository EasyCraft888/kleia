# language: en
@F15-2
Feature: The light model of the micro-features
  The core's micro-features (the suggestion of the next message, the
  title of a conversation, the summary of a command to confirm) ask a
  fast and cheap model for a few words: the light model, a capability of
  its own (ADR 0098). The user chooses it, a provider and a model of the
  settings or the Kleia toolkit; with no choice, it is the toolkit when the
  toolkit is in use and advertises one in Toolkit.Info, and none otherwise.
  Each micro-feature has its switch: absent, it follows the situation (on
  with the toolkit's light model, off otherwise); true or false is the
  user's choice, kept when the toolkit comes or goes. Only a value that
  differs from the situation's default is written.

  Every micro-feature reaches the light model through one helper of the
  core: it answers nothing when the switch is off or there is no light
  model, cuts the input to 2,000 tokens and the answer to 150, records the
  usage with no conversation, and answers nothing when the call fails,
  never trying another model.

  The scenarios drive the Wails service of the section and the helper on a
  real configuration file; the toolkit's Toolkit.Info answer and the
  models are fakes.

  Background:
    Given a configuration file with the provider "lmstudio"

  Scenario: a light model provider the file does not declare is a problem, never a crash
    When the configuration file names the light model provider "ghost" with the model "tiny"
    Then loading the file reports a problem on "light_model.provider"
    And no light model is chosen

  Scenario: the Kleia toolkit is preselected when it offers a light model
    Given transcription uses the Kleia toolkit
    And the toolkit advertises a light model
    When the user opens the light model section
    Then the section shows no choice, the light model in force being "kleia_toolkit"
    And the switches "suggestions", "titles" and "command_summaries" are on, following the situation

  Scenario: without a toolkit that offers one, there is no light model and every switch is off
    Given transcription uses the Kleia toolkit
    And the toolkit does not advertise a light model
    When the user opens the light model section
    Then the section shows no choice and no light model in force
    And the switches "suggestions", "titles" and "command_summaries" are off, following the situation

  Scenario: a switch the user sets explicitly is kept when the toolkit goes away
    Given transcription uses the Kleia toolkit
    And the toolkit advertises a light model
    When the user turns the switch "suggestions" off
    And the user turns the switch "titles" on
    Then the configuration file holds the light model switch "suggestions" set to false
    And the configuration file holds no light model switch "titles"
    When the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And transcription no longer uses the Kleia toolkit
    And the user opens the light model section
    Then the switch "suggestions" is off, by the user's choice
    And the switch "titles" is off, following the situation
    When the user turns the switch "titles" off
    Then the configuration file holds no light model switch "titles"

  Scenario: choosing the light model writes one line to the application log
    Given the application log is captured
    When the user chooses the light model "lmstudio" with the model "qwen3-4b"
    Then the configuration file holds the light model "lmstudio" with the model "qwen3-4b"
    And the application log records 1 provider choice change of "light_model" from "none" to "lmstudio"

  Scenario: the helper answers nothing when the switch is off or there is no light model
    Given the light model "lmstudio" answers "A title"
    When a micro-feature asks the light model for "titles"
    Then the micro-feature gets no answer
    And the light model received no request
    When the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And a micro-feature asks the light model for "titles"
    Then the micro-feature gets no answer
    And the light model received no request

  Scenario: the helper cuts the input and caps the answer
    Given the light model "lmstudio" answers "Shall I draft the reply?"
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "suggestions" on
    When a micro-feature asks the light model for "suggestions" with 3 messages of 4000 words
    Then the micro-feature gets the answer "Shall I draft the reply?"
    And the light model received 1 request, for the model "qwen3-4b", capped at 150 tokens
    And the request holds at most 2000 tokens, the end of the last message whole

  Scenario: the usage of a call is recorded with no conversation
    Given the light model "lmstudio" answers "A title"
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "titles" on
    When a micro-feature asks the light model for "titles"
    Then the micro-feature gets the answer "A title"
    And the usage of "lmstudio" "qwen3-4b" is recorded with no conversation

  Scenario: a failed call answers nothing and no other model is tried
    Given the light model "lmstudio" fails with the code "model.unreachable"
    And the default model is "anthropic/claude"
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "suggestions" on
    When a micro-feature asks the light model for "suggestions"
    Then the micro-feature gets no answer
    And only the model "lmstudio/qwen3-4b" was asked
