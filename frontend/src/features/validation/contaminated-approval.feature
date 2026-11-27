# language: en
@E27-5
Feature: Approval in a contaminated conversation
  In a conversation that holds external content, every approval dialog (a
  tool call to confirm or a permission request) shows a warning and offers
  exactly "Yes, this time" and "Yes, always, even in contaminated
  conversations", plus refuse (ADR 0079). "Always" asks where to save it:
  this conversation, or the user's defaults. It is hidden when the strict
  rule is on or the tool asks every time.

  Scenario: a tool call to confirm warns and offers "this time" and "always"
    Given a pending validation of "files.write" in a contaminated conversation
    Then a warning says the conversation contains external content
    And the choices read "Yes, this time" and "Yes, always, even in contaminated conversations"
    And "For this session" is not offered

  Scenario: approving this time
    Given a pending validation of "files.write" in a contaminated conversation
    When I click "Approve"
    Then the validation is answered "approved" for the scope "once"

  Scenario: always, for this conversation
    Given a pending validation of "files.write" in a contaminated conversation
    When I choose "Yes, always, even in contaminated conversations"
    Then the dialog asks where to save it: "This conversation" or "My defaults (every conversation)"
    And the warning says the tool will run without asking, even in contaminated conversations
    When I click "Approve"
    Then the validation is answered "approved", even in contaminated conversations, for "conversation"

  Scenario: always, for the user's defaults
    Given a pending validation of "files.write" in a contaminated conversation
    When I choose "Yes, always, even in contaminated conversations"
    And I choose "My defaults (every conversation)" and click "Approve"
    Then the validation is answered "approved", even in contaminated conversations, for "defaults"

  Scenario: the strict rule hides "always"
    Given a pending validation of "files.write" in a contaminated conversation offered "once" only
    Then a warning says the conversation contains external content
    And the only choice reads "Yes, this time"

  Scenario: a tool set to Ask shows both the taint and its own reason
    Given a pending validation of "notes.create", set to Ask, in a contaminated conversation
    Then the reason says the conversation contains external content
    And the reason says "notes.create" is set to Ask

  Scenario: a call outside its constraints shows both the taint and the constraints
    Given a pending validation of "files.write", outside its constraints, in a contaminated conversation
    Then the reason says the conversation contains external content
    And the reason says the call is outside the constraints of "files.write"

  Scenario: a permission request in a contaminated conversation offers "this time" and "always"
    Given a pending request for "files.write" at "auto" in a contaminated conversation
    Then a warning says the conversation contains external content
    When I choose "Yes, always, even in contaminated conversations"
    And I choose "This conversation" and click "Grant"
    Then the validation is answered "approved", even in contaminated conversations, for "conversation"

  Scenario: a permission asked at "Ask before each call" keeps its usual choices, behind the warning
    Given a pending request for "notes.create" at "confirm" in a contaminated conversation
    Then a warning says the conversation contains external content
    And the choices read "Once" and "For this conversation"

  Scenario: an action outside its constraints offers "yes, this time" only, and says why
    Given a pending validation of "files.write", outside its constraints, in a contaminated conversation offered "once" only
    Then the only choice reads "Yes, this time"
    And the dialog says "always" would widen the constraints

  Scenario: the dialog is translated
    Given a pending validation of "files.write" in a contaminated conversation, shown in "fr"
    Then the choices read "Oui, cette fois" and "Oui, toujours, même dans les conversations contaminées"
