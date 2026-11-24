# language: en
@E7-13
Feature: Ask-user tool
  The core tool core.ask_user lets the agent ask the user for structured
  input; the agent waits for the answer, which comes back as the tool
  result: accept with the data, decline or cancel.

  Scenario: the user's answer comes back to the model
    Given the model asks the user "Which room?" with a required choice "room" among "A" and "B"
    When the user asks the assistant "Book a room"
    And the question is pending in the interface
    And the user answers {"room": "B"}
    Then the model receives the tool result {"action":"accept","content":{"room":"B"}}
    And the conversation is not tainted

  Scenario: the user declines
    Given the model asks the user "Which room?" with a required choice "room" among "A" and "B"
    When the user asks the assistant "Book a room"
    And the question is pending in the interface
    And the user declines the question
    Then the model receives the tool result {"action":"decline"}

  Scenario: an answer outside the schema is refused and the question stays
    Given the model asks the user "Which room?" with a required choice "room" among "A" and "B"
    When the user asks the assistant "Book a room"
    And the question is pending in the interface
    Then the answer {"room": "Z"} is refused with the error code "question.invalid_answer"
    And the question is still pending

  Scenario: stopping the agent cancels the question
    Given the model asks the user "Which room?" with a required choice "room" among "A" and "B"
    When the user asks the assistant "Book a room"
    And the question is pending in the interface
    And the user stops the agent
    Then no question is pending any more

  Scenario: a secret field is refused before anything is shown
    Given the model asks the user "Password?" with a secret field "password"
    When the user asks the assistant "Log in"
    Then the call to "core.ask_user" ends "invalid_args" without any question shown

  Scenario: a multi-select answer comes back as a list
    Given the model asks the user "Which days?" with the schema:
      """
      {"type": "object", "required": ["days"], "properties": {
        "days": {"type": "array", "minItems": 1, "uniqueItems": true,
                 "items": {"type": "string", "enum": ["Mon", "Tue", "Wed"]}}}}
      """
    When the user asks the assistant "Plan my week"
    And the question is pending in the interface
    And the user answers {"days": ["Mon", "Wed"]}
    Then the model receives the tool result {"action":"accept","content":{"days":["Mon","Wed"]}}

  Scenario: a section answer comes back as a nested object
    Given the model asks the user "Your trip?" with the schema:
      """
      {"type": "object", "properties": {
        "trip": {"type": "object", "title": "Trip", "required": ["city"], "properties": {
          "city": {"type": "string"}, "nights": {"type": "integer", "minimum": 1}}}}}
      """
    When the user asks the assistant "Book a trip"
    And the question is pending in the interface
    And the user answers {"trip": {"city": "Lyon", "nights": 2}}
    Then the model receives the tool result {"action":"accept","content":{"trip":{"city":"Lyon","nights":2}}}

  Scenario: a required field of a section is enforced
    Given the model asks the user "Your trip?" with the schema:
      """
      {"type": "object", "properties": {
        "trip": {"type": "object", "required": ["city"], "properties": {"city": {"type": "string"}}}}}
      """
    When the user asks the assistant "Book a trip"
    And the question is pending in the interface
    Then the answer {"trip": {}} is refused with the error code "question.invalid_answer"
    And the question is still pending

  Scenario: a secret hidden in a section is refused before anything is shown
    Given the model asks the user "Account?" with the schema:
      """
      {"type": "object", "properties": {
        "account": {"type": "object", "properties": {"password": {"type": "string", "format": "password"}}}}}
      """
    When the user asks the assistant "Log in"
    Then the call to "core.ask_user" ends "invalid_args" without any question shown

  Scenario: an unsupported keyword is refused with a reason the model can act on
    Given the model asks the user "Parking?" with the schema:
      """
      {"type": "object", "if": {}, "properties": {"parking": {"type": "boolean"}}}
      """
    When the user asks the assistant "Book a room"
    Then the call to "core.ask_user" ends "invalid_args" without any question shown
    And the model is told the schema is refused, naming "keyword=if"

  Scenario: presentation hints reach the interface
    Given the model asks the user "Anything to add?" with the schema:
      """
      {"type": "object", "properties": {"notes": {"type": "string"}}}
      """
    And the model gives the presentation hints:
      """
      {"fields": {"notes": {"widget": "textarea", "placeholder": "Dietary needs, access…"}}}
      """
    When the user asks the assistant "Book a room"
    Then the pending question carries the widget "textarea" for "notes"

  Scenario: a hint that does not fit its field is refused before anything is shown
    Given the model asks the user "How many?" with the schema:
      """
      {"type": "object", "properties": {"people": {"type": "integer"}}}
      """
    And the model gives the presentation hints:
      """
      {"fields": {"people": {"widget": "textarea"}}}
      """
    When the user asks the assistant "Book a room"
    Then the call to "core.ask_user" ends "invalid_args" without any question shown
    And the model is told the schema is refused, naming "keyword=widget"

  Scenario: a hint on a field the schema does not have is refused
    Given the model asks the user "How many?" with the schema:
      """
      {"type": "object", "properties": {"people": {"type": "integer"}}}
      """
    And the model gives the presentation hints:
      """
      {"order": ["people", "pets"]}
      """
    When the user asks the assistant "Book a room"
    Then the call to "core.ask_user" ends "invalid_args" without any question shown
    And the model is told the schema is refused, naming "keyword=order"
