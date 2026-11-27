# language: en
@E27-4
Feature: Permission request in the validation dialog
  The model may ask for a permission with permissions.request (ADR 0079).
  The dialog shows the tool, the level, the bounds and the reason, set apart
  as the model's own words. The user grants it once, for this conversation,
  or refuses. A request above the user's own rules cannot be granted for the
  conversation, and the dialog says why.

  Scenario: the request shows the tool, the level, the bounds and the model's reason
    Given a pending request for "files.write" at "auto" inside "/home/me/Projects" because "I write the report there"
    Then the dialog is titled "The assistant asks for a permission"
    And the request reads "files.write", "Run without asking" and "/home/me/Projects"
    And the reason "I write the report there" is marked as the assistant's words

  Scenario: grant for this conversation
    Given a pending request for "files.write" at "auto" inside "/home/me/Projects" because "I write the report there"
    When I choose "For this conversation" and click "Grant"
    Then the request is answered "approved" for the scope "conversation"

  Scenario: grant once
    Given a pending request for "files.write" at "auto" inside "/home/me/Projects" because "I write the report there"
    When I click "Grant"
    Then the request is answered "approved" for the scope "once"

  Scenario: refusing returns a refusal with a note
    Given a pending request for "files.write" at "auto" inside "/home/me/Projects" because "I write the report there"
    When I write the note "Not this folder" and click "Refuse"
    Then the request is answered "rejected" with the note "Not this folder"

  Scenario: a request above the user's rules cannot be granted for the conversation
    Given a pending request for "notes.create" at "auto" above the user's rules
    Then "For this conversation" is disabled
    When I focus "For this conversation"
    Then the dialog explains that the user's own rules are stricter for this tool

  Scenario: the request is translated
    Given a pending request for "files.write" at "confirm" without bounds, shown in "fr"
    Then the dialog is titled "L'assistant demande une permission"
    And the request reads "files.write", "Demander avant chaque appel" and "Aucune : chaque appel de l'outil"
