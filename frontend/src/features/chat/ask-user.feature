# language: en
@E7-13
Feature: Questions from the agent
  The agent can ask the user for structured input: the form is shown inline
  in the conversation, under the turn that asked, and the agent waits.

  Background:
    Given the assistant asks "Which room do you want?" with a required choice "Room" among "A" and "B"

  Scenario: the question is shown inline with who asks
    When the conversation is open
    Then the question "Which room do you want?" is shown, asked by "The assistant asks"
    And it has the field "Room"

  Scenario: send an answer
    When the conversation is open
    And I choose "B" for "Room" and click "Send"
    Then the question is answered "accept" with {"room": "B"}

  Scenario: decline the question
    When the conversation is open
    And I click "Decline"
    Then the question is answered "decline"

  Scenario: the backend refuses the answer field by field
    Given the backend refuses the answer with "enum" on "/room"
    When the conversation is open
    And I choose "B" for "Room" and click "Send"
    Then the error "Choose one of: A, B." is shown in the question

  Scenario: a plugin asking in a tainted conversation is flagged
    Given the question comes from the plugin "docker" in a tainted conversation
    When the conversation is open
    Then the question is asked by "The docker plugin asks"
    And the warning "this question may come from it" is shown

  Scenario: the question is translated
    When the conversation is open in "fr"
    Then the buttons read "Envoyer" and "Refuser"

  Scenario: choose several values
    Given the question instead asks "Which days?" with the choices "Days" among "Mon", "Tue" and "Wed"
    When the conversation is open
    Then the field "Days" reads "multiple choice"
    When I tick "Wed" then "Mon" and click "Send"
    Then the question is answered "accept" with {"days": ["Mon", "Wed"]}

  Scenario: a default inside a section is sent
    Given the question instead asks "Your trip?" with a section "Trip" whose field "Nights" defaults to 2
    When the conversation is open
    Then the section "Trip" is shown
    When I click "Send"
    Then the question is answered "accept" with {"trip": {"nights": 2}}

  Scenario: a long text is asked in a text area with its placeholder
    Given the question instead asks "Anything to add?" with a field "Notes" shown as a text area reading "Dietary needs, access…"
    When the conversation is open
    And I type "No nuts" in the text area "Notes" and click "Send"
    Then the question is answered "accept" with {"notes": "No nuts"}

  Scenario: a choice is shown as radio buttons
    Given the question instead asks "Which room?" with a choice "Room" among "A" and "B" shown as radio buttons
    When the conversation is open
    And I pick the radio button "B" and click "Send"
    Then the question is answered "accept" with {"room": "B"}

  Scenario: add a guest to a repeated group
    Given the question instead asks "Who is coming?" with a group "Guests" of "Name"
    When the conversation is open
    And I add an item to "Guests" and type "Ann" in its "Name", then click "Send"
    Then the question is answered "accept" with {"guests": [{"name": "Ann"}]}

  Scenario: a field appears when its condition holds
    Given the question instead asks "Parking?" with a switch "Parking" that reveals "Plate"
    When the conversation is open
    Then there is no field "Plate"
    When I turn on "Parking"
    Then the field "Plate" is shown
