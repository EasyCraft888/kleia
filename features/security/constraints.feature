# language: en
Feature: Constraints on what a tool may touch
  A permission rule may bound what its tool touches (ADR 0079): folder roots
  for the files tools, accounts for the email tools, recipients or domains
  for email.send. A call inside them gets the rule's level; a call outside
  them asks, or is refused when the rule says so, and never runs silently.
  A conversation's rules can narrow the user's constraints, never widen
  them: each side is resolved with its own constraints, the stricter wins.

  Background:
    Given the files tools may reach the folder "~"

  @E27-2
  Scenario: a file written inside the rule's folders runs on its own, outside it asks
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    When the model creates the file "~/Projects/notes.txt"
    Then the call runs without asking
    And the file "~/Projects/notes.txt" exists
    When the model creates the file "~/Other/notes.txt"
    Then the user is asked because the call is outside the constraints
    And the file "~/Other/notes.txt" exists

  @E27-2
  Scenario: a call outside the rule's folders is refused when the rule says so
    Given the user's rule "files.delete" at level "confirm" within the folders "~/Projects", refused outside
    And the file "~/Other/keep.txt" exists already
    When the model deletes the file "~/Other/keep.txt"
    Then the call is refused as outside the constraints
    And the user is not asked
    And the file "~/Other/keep.txt" exists
    And the model is still offered the tool "files.delete"

  @E27-2
  Scenario: a folder is matched path element by path element
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    When the model creates the file "~/Projects-old/notes.txt"
    Then the user is asked because the call is outside the constraints

  @E27-2
  Scenario: an email to a domain the rule does not allow asks
    Given the email account "work"
    And the user's rule "email.send" at level "auto" for the recipients "@example.org, bob@friends.net"
    When the model sends an email to "Alice@Example.org"
    Then the call runs without asking
    And 1 email has been sent
    When the model sends an email to "eve@friends.net"
    Then the user is asked because the call is outside the constraints
    When the model sends an email to "carol@mail.example.org"
    Then the user is asked because the call is outside the constraints

  @E27-2
  Scenario: an email from an account the rule does not allow asks
    Given the email account "work"
    And the email account "home"
    And the user's rule "email.send" at level "auto" for the accounts "work"
    When the model sends an email from "work" to "alice@example.org"
    Then the call runs without asking
    When the model sends an email from "home" to "alice@example.org"
    Then the user is asked because the call is outside the constraints

  @E27-2
  Scenario: a conversation narrows the user's folders
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    And the conversation's rule "files.create" at level "auto" within the folders "~/Projects/kleia"
    When the model creates the file "~/Projects/kleia/notes.txt"
    Then the call runs without asking
    When the model creates the file "~/Projects/other.txt"
    Then the user is asked because the call is outside the constraints

  @E27-2
  Scenario: a conversation rule trying to widen the user's folders is clamped
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    And the conversation's rule "files.create" at level "auto" within the folders "~"
    When the model creates the file "~/Other/notes.txt"
    Then the user is asked because the call is outside the constraints

  @E27-2
  Scenario: a conversation rule without constraints does not lift the user's
    Given the user's rule "files.delete" at level "confirm" within the folders "~/Projects", refused outside
    And the conversation's rule "files.delete" at level "confirm"
    And the file "~/Other/keep.txt" exists already
    When the model deletes the file "~/Other/keep.txt"
    Then the call is refused as outside the constraints
    And the file "~/Other/keep.txt" exists

  @E27-2
  Scenario: approving for the session covers the next calls outside the constraints
    Given the user's rule "files.create" at level "auto" within the folders "~/Projects"
    And the user approves every call for the session
    When the model creates the file "~/Other/a.txt"
    And the model creates the file "~/Other/b.txt"
    Then the user was asked 1 time

  @E27-2
  Scenario: invalid constraints are refused when saved
    When the user saves for the conversation the rule "files.create" at level "auto" within the folders "Projects"
    Then the save is refused with the code "settings.invalid_constraint" for the pattern "files.create" and the kind "folders"

  @E27-2
  Scenario: a search of an allowed folder does not follow a link out of it
    Given the user's rule "files.search" at level "auto" within the folders "~/Projects"
    And the file "~/Other/secret.txt" exists already
    And the file "~/Projects/notes.txt" exists already
    And "~/Projects/shortcut.txt" is a link to "~/Other/secret.txt"
    When the model searches "~/Projects" for the files named "*.txt"
    Then the call runs without asking
    And the search finds "notes.txt" only

  @E27-2
  Scenario: listing every email account asks when the rule allows only some of them
    Given the email account "work"
    And the email account "home"
    And the user's rule "email.list" at level "auto" for the accounts "work"
    When the model lists the emails of "work"
    Then the user is not asked
    When the model lists the emails of every account
    Then the user is asked because the call is outside the constraints
