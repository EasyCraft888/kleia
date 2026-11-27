# language: en
Feature: Dedicated permission for contaminated conversations
  Saying "always" in a clean conversation does not cover a contaminated one
  (ADR 0079). Once a conversation holds untrusted content, no approval given
  while it was clean, no rule at "auto" for a side effect and no rule granted
  by permissions.request makes a call run without asking. Its dialogs show
  the warning and offer "yes, this time" and "yes, always, even in
  contaminated conversations", saved where the user chooses: this
  conversation or their defaults. Such a dedicated grant then answers the
  calls that would ask, in contaminated and clean conversations alike. It
  follows the chain user → conversation, never applies to a forbidden tool,
  and a once-only tool stays once-only.

  Background:
    Given a rule "notes.*" at level "confirm"
    And a rule "files.*" at level "auto"
    And a rule "email.send" at level "forbidden"
    And a side-effect tool "notes.create"
    And a side-effect tool "files.write"
    And a side-effect tool "email.send"

  @E27-5
  Scenario: an approval for the session given while clean asks again once the conversation is contaminated
    Given the user approves for the session
    And the model has already called "notes.create" once
    When the conversation is already tainted
    And the model calls the tool "notes.create"
    Then 2 validations have been requested
    And the validation warns that the conversation is tainted

  @E27-5
  Scenario: a rule at "auto" for a side effect asks in a contaminated conversation
    Given the conversation is already tainted
    And the user approves once
    When the model calls the tool "files.write"
    Then a validation is requested because of the taint

  @E27-5
  Scenario: a rule granted by permissions.request asks again once the conversation is contaminated
    Given the core tool permissions.request
    And a conversation "c" whose rules the user saved as:
      | pattern     | level   |
      | notes.*     | confirm |
      | files.*     | auto    |
      | files.write | confirm |
    And the user approves for this conversation
    When the model of "c" asks for the level "auto" on "files.write" because "I write the report"
    And the conversation is already tainted
    And the user approves once
    And the model of "c" calls the tool "files.write"
    Then a validation is requested because of the taint
    And 2 validations have been requested

  @E27-5
  Scenario: a contaminated conversation's dialog warns and offers "yes, this time" and "yes, always, even in contaminated conversations"
    Given the conversation is already tainted
    And the user approves once
    When the model calls the tool "notes.create"
    Then the validation offers the scopes "once", "conversation" and "defaults"
    And the validation warns that the conversation is tainted
    When the model calls the tool "notes.create"
    Then 2 validations have been requested

  @E27-5
  Scenario: "always, even in contaminated conversations" saved for this conversation answers its next calls, clean or not
    Given the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for this conversation
    When the model calls the tool "notes.create"
    And the model calls the tool "notes.create"
    Then 1 validations have been requested
    And the conversation trusts "notes.create" even when contaminated
    And the user's defaults do not trust "notes.create" even when contaminated
    When the conversation is clean again
    And the model calls the tool "notes.create"
    Then 1 validations have been requested

  @E27-5
  Scenario: "always, even in contaminated conversations" saved in the user's defaults covers every conversation
    Given a conversation "a" with a copy of the user's rules
    And a conversation "b" with a copy of the user's rules
    And the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for their defaults
    When the model of "a" calls the tool "notes.create"
    And the model of "b" calls the tool "notes.create"
    Then 1 validations have been requested
    And the user's defaults trust "notes.create" even when contaminated

  @E27-5
  Scenario: a grant that could not be saved does not run the call
    Given a conversation "c" with a copy of the user's rules
    And the conversations' settings cannot be saved
    And the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for this conversation
    When the model of "c" calls the tool "notes.create"
    Then the call ends with "failed" with the code "command.grant_unsaved"
    And the tool "notes.create" is not run

  @E27-5
  Scenario: the user sets and revokes a dedicated permission in the conversation panel
    Given a conversation "c" with a copy of the user's rules
    And the conversation is already tainted
    When the user trusts "notes.create" even when contaminated in the panel of "c"
    And the model of "c" calls the tool "notes.create"
    Then no validation is requested
    When the user revokes the dedicated permission of "notes.create" in the panel of "c"
    And the user approves once
    And the model of "c" calls the tool "notes.create"
    Then 1 validations have been requested

  @E27-5
  Scenario: the user sets and revokes a dedicated permission in their settings
    Given the conversation is already tainted
    And the user trusts "notes.create" even when contaminated in their settings
    When the model calls the tool "notes.create"
    Then no validation is requested
    When the user revokes the dedicated permission of "notes.create" in their settings
    And the user approves once
    And the model calls the tool "notes.create"
    Then 1 validations have been requested

  @E27-5
  Scenario: a grant of the user's defaults does not cover a conversation whose rules made the tool stricter
    Given the user trusts "files.write" even when contaminated in their settings
    And a conversation "open" with a copy of the user's rules
    And a conversation "strict" whose rules the user saved as:
      | pattern     | level   |
      | notes.*     | confirm |
      | files.*     | auto    |
      | files.write | confirm |
    And the conversation is already tainted
    And the user approves once
    When the model of "open" calls the tool "files.write"
    Then no validation is requested
    When the model of "strict" calls the tool "files.write"
    Then 1 validations have been requested

  @E27-5
  Scenario: a grant held by the conversation covers it, even with its stricter rules
    Given a conversation "strict" whose rules the user saved as:
      | pattern     | level   |
      | notes.*     | confirm |
      | files.*     | auto    |
      | files.write | confirm |
    And the user trusts "files.write" even when contaminated in the panel of "strict"
    And the conversation is already tainted
    When the model of "strict" calls the tool "files.write"
    Then no validation is requested
    And the call ends with "succeeded"

  @E27-5
  Scenario: a forbidden tool stays forbidden whatever the grants
    Given the user trusts "email.send" even when contaminated in their settings
    And the conversation is already tainted
    When the model calls the tool "email.send"
    Then the call ends with "forbidden"
    And no validation is requested

  @E27-5
  Scenario: a once-only tool stays once-only, contaminated or not
    Given a rule "mail.send" at level "confirm"
    And a side-effect tool "mail.send" that allows "once" approvals only
    And the user trusts "mail.send" even when contaminated in their settings
    And the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for their defaults
    When the model calls the tool "mail.send"
    Then the validation offers only the scope "once"
    When the conversation is clean again
    And the model calls the tool "mail.send"
    Then 2 validations have been requested

  @E27-5
  Scenario: with the strict rule, "always" is hidden but the grants of the settings still apply
    Given the user restored the strict rule for tainted conversations
    And the user trusts "notes.create" even when contaminated in their settings
    And the conversation is already tainted
    And the user approves once
    When the model calls the tool "files.write"
    Then the validation offers only the scope "once"
    When the model calls the tool "notes.create"
    Then 1 validations have been requested

  @E27-5
  Scenario: a permission request in a contaminated conversation saves the grant and the rule
    Given the core tool permissions.request
    And a conversation "c" whose rules the user saved as:
      | pattern     | level   |
      | notes.*     | confirm |
      | files.*     | auto    |
      | files.write | confirm |
    And the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for this conversation
    When the model of "c" asks for the level "auto" on "files.write" because "I write the report"
    Then the validation offers the scopes "once", "conversation" and "defaults"
    And the validation warns that the conversation is tainted
    And the permission request is answered "granted" for the scope "conversation"
    And the rules of "c" give "files.write" the level "auto"
    And the conversation "c" trusts "files.write" even when contaminated
    When the model of "c" calls the tool "files.write"
    Then the call ends with "succeeded"
    And 1 validations have been requested

  @E27-5
  Scenario: a dedicated grant bounded to folders covers only the calls inside them
    Given the user trusts "files.delete" even when contaminated within the folders "~/Projects"
    And the file "~/Projects/old.txt" exists already
    And the file "~/Other/keep.txt" exists already
    When the model deletes the file "~/Projects/old.txt"
    Then the user is not asked
    When the model deletes the file "~/Other/keep.txt"
    Then the user was asked 1 time

  @E27-5
  Scenario: a permission request at "confirm" saves the rule only, never a dedicated grant
    Given the core tool permissions.request
    And a conversation "c" whose rules the user saved as:
      | pattern      | level     |
      | notes.*      | confirm   |
      | notes.create | forbidden |
      | files.*      | auto      |
    And the conversation is already tainted
    And the user approves for this conversation
    When the model of "c" asks for the level "confirm" on "notes.create" because "a note to take"
    Then the validation offers only the scope "conversation"
    And the permission request is answered "granted" for the scope "conversation"
    And the rules of "c" give "notes.create" the level "confirm"
    And the conversation "c" does not trust "notes.create" even when contaminated
    When the user approves once
    And the model of "c" calls the tool "notes.create"
    Then 2 validations have been requested

  @E27-5
  Scenario: an action outside its rule's constraints offers "yes, this time" only
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    And the conversation of the files holds external content
    And the user answers "yes, always, even in contaminated conversations" for this conversation
    When the model creates the file "~/Other/notes.txt"
    Then the user is asked because the call is outside the constraints
    And the last dialog offered "yes, this time" only
    And the conversation of the files trusts nothing even when contaminated

  @E27-5
  Scenario: "always" from a dialog keeps the bounds of the rule that set the level
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    And the conversation of the files holds external content
    And the user answers "yes, always, even in contaminated conversations" for this conversation
    When the model creates the file "~/Projects/a.txt"
    Then the conversation of the files trusts "files.create" within the folders "~/Projects" even when contaminated
    When the model creates the file "~/Projects/b.txt"
    Then the user was asked 1 time
    When the model creates the file "~/Other/c.txt"
    Then the user was asked 2 times

  @E27-5
  Scenario: an incognito conversation is never offered the user's defaults
    Given an incognito conversation "secret"
    And the conversation is already tainted
    And the user approves once
    When the model of "secret" calls the tool "notes.create"
    Then the validation offers the scopes "once" and "conversation"
