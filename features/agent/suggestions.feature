# language: en
@F15-4
Feature: Next-message suggestion by the light model
  Once a turn ended properly, the light model (ADR 0098) suggests the next
  message the user is most likely to type, from the last message and the
  last reply, in the background: the end of the turn never waits for it.
  The suggestion reaches the interface on the conversation's agent stream,
  after the turn's end, within 3 seconds, or never. It is never stored in
  the conversation and never sent on its own: the user takes it with Tab
  and sends it like any message.

  The answer is untrusted: only its first line is kept, as plain text,
  without surrounding quotes, cut at 200 characters. A failed or cancelled
  turn, a confirmation or a question waiting for the user, the suggestions
  switch off, a failed or slow light model: no suggestion, and no error.

  The scenarios run the session and the light model helper as the
  composition root wires them, with the interface's validations and
  questions; the main model and the light model are scripted fakes, and the
  light model's deadline is shortened.

  Background:
    Given the light model "lmstudio" is chosen with the suggestions switch on

  Scenario: a turn that ended properly gets a suggestion after its end
    Given the light model suggests "And the train from Lisbon to Porto?"
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a three-day plan."
    Then the interface is sent the suggestion "And the train from Lisbon to Porto?" after the end of the turn
    And the light model was sent the last message and the last reply between their tags
    And the light model was asked for one short next message in the language of the conversation
    And the saved conversation does not hold the suggestion

  Scenario: every turn that ended properly gets its own suggestion
    Given the light model suggests "Book the hotel"
    And the user sent "Plan a trip to Lisbon" and the assistant replied "Here is a plan."
    When the user sends "Add a day in Porto" and the assistant replies "Day 4 is in Porto."
    Then the interface was sent 2 suggestions
    And the light model was last sent "Add a day in Porto" and "Day 4 is in Porto."

  Scenario: a failed turn gets no suggestion
    Given the light model suggests "Try again"
    When the user sends "Plan a trip to Lisbon" and the assistant fails
    Then the interface was sent no suggestion
    And the light model was asked for a suggestion 0 times

  Scenario: a cancelled turn gets no suggestion
    Given the light model suggests "Try again"
    When the user sends "Plan a trip to Lisbon" and stops the reply
    Then the interface was sent no suggestion
    And the light model was asked for a suggestion 0 times

  Scenario: no suggestion while a confirmation waits for the user
    Given the light model suggests "Yes, send it"
    And a confirmation waits for the user in the conversation
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent no suggestion
    And the light model was asked for a suggestion 0 times

  Scenario: no suggestion while a question waits for the user
    Given the light model suggests "Next month"
    And a question waits for the user in the conversation
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent no suggestion
    And the light model was asked for a suggestion 0 times

  Scenario: with the suggestions switch off, the light model is not asked
    Given the suggestions switch is off
    And the light model suggests "Book the hotel"
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent no suggestion
    And the light model was asked for a suggestion 0 times

  Scenario: a failed light model call gives no suggestion and no error
    Given the light model fails to suggest
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent no suggestion
    And the interface was sent no error

  Scenario: a light model slower than its deadline gives no suggestion
    Given the light model does not suggest in time
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent no suggestion
    And the interface was sent no error

  Scenario Outline: the light model's answer is cleaned into a suggestion
    Given the light model answers the suggestion <answer>
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent <suggestions>

    Examples:
      | answer                                                     | suggestions                                    |
      | "\"Book the hotel\""                                       | the suggestion "Book the hotel"                |
      | "\n«Réserve l'hôtel»\nBecause the user travels."           | the suggestion "Réserve l'hôtel"               |
      | "\"\"\n\n"                                                 | no suggestion                                  |

  Scenario: a long answer is cut at 200 characters
    Given the light model answers a suggestion of 300 characters
    When the user sends "Plan a trip to Lisbon" and the assistant replies "Here is a plan."
    Then the interface was sent a suggestion of 200 characters
