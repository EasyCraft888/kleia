# language: en
Feature: Permission requests and grants in the journal
  What was asked and granted can be checked (ADR 0079). Every permission
  request is a journal entry with the level asked, the tool (unless it is
  unknown), the answer and its scope; the grant it saved (a rule for this
  conversation, a one-shot grant, a dedicated permission of contaminated
  conversations) is recorded on that entry with its tool, level, scope,
  constraints and whether it holds even when contaminated. So is an
  approval for the session or a dedicated permission saved from a tool
  call's dialog, on that call's entry. A call that runs without asking
  because of a one-shot grant, an approval for the session or a dedicated
  permission is journaled with the decision "granted" and the grant's
  scope; a rule granted for this conversation is a rule like any other, so
  the calls it allows are journaled "auto". The journal keeps metadata
  only: never the reason the model gave. In incognito with the Audit log
  switch in effect, nothing is journaled (ADR 0036).

  Background:
    Given incognito is not turned on
    And the following rules:
      | pattern      | level   |
      | files.*      | auto    |
      | notes.create | confirm |
    And a side-effect tool "files.write"
    And a side-effect tool "notes.create"
    And the tool "files.write" tells the folder of its path
    And the core tool permissions.request
    And a conversation "c" whose rules the user saved as:
      | pattern      | level   |
      | files.*      | auto    |
      | files.write  | confirm |
      | notes.create | confirm |

  @E27-6
  Scenario: a request granted for this conversation is journaled with its answer, its scope and its constraints, never its reason
    Given the user approves for this conversation
    When the model of "c" asks for the level "auto" on "files.write" inside the folder "/home/me/Projects" because "the quarterly report"
    Then the journal records the request for "files.write" at the level "auto" answered "granted" for the scope "conversation"
    And the journal records the request's grant of "files.write" at the level "auto" for the scope "conversation" inside the folder "/home/me/Projects"
    And the journal never holds "the quarterly report"
    When the model of "c" writes the file "/home/me/Projects/report.md" with the tool "files.write"
    Then the journal records the call of "files.write" with the decision "auto" and no grant

  @E27-6
  Scenario: a refused request is journaled with its answer and no grant
    Given the user refuses with the note "not now"
    When the model of "c" asks for the level "auto" on "files.write" because "the quarterly report"
    Then the journal records the request for "files.write" at the level "auto" answered "refused"
    And the journal records no grant for the request

  @E27-6
  Scenario Outline: a request answered without a dialog is journaled with its answer
    When the model of "c" asks for the level "<level>" on "<tool>" because "the task needs it"
    Then no validation is requested
    And the journal records the request for "<tool>" at the level "<level>" answered "<status>"
    And the journal records no grant for the request

    Examples:
      | tool         | level   | status          |
      | nothing.here | auto    | unknown_tool    |
      | notes.create | confirm | already_allowed |

  @E27-6
  Scenario: granted once, the call it answers is journaled as granted, the next one as approved
    Given the user approves once
    When the model of "c" asks for the level "auto" on "files.write" because "a single file to write"
    Then the journal records the request for "files.write" at the level "auto" answered "granted" for the scope "once"
    And the journal records the request's grant of "files.write" at the level "auto" for the scope "once"
    When the model of "c" calls the tool "files.write"
    Then the journal records the call of "files.write" with the decision "granted" for the scope "once"
    When the model of "c" calls the tool "files.write"
    Then the journal records the call of "files.write" with the decision "approved" and no grant

  @E27-6
  Scenario: an approval for the session is journaled with its call, then the calls it answers as granted
    Given the user approves for the session
    When the model of "c" calls the tool "notes.create"
    Then the journal records the call of "notes.create" with the decision "approved" for the scope "session"
    When the model of "c" calls the tool "notes.create"
    Then 1 validations have been requested
    And the journal records the call of "notes.create" with the decision "granted" for the scope "session"

  @E27-6
  Scenario Outline: the dedicated permission is journaled where it was saved, and the calls it answers as granted
    Given the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for <where>
    When the model of "c" calls the tool "notes.create"
    Then the journal records the call of "notes.create" with the decision "approved" for the scope "<scope>" even when contaminated
    When the model of "c" calls the tool "notes.create"
    Then 1 validations have been requested
    And the journal records the call of "notes.create" with the decision "granted" for the scope "<scope>" even when contaminated

    Examples:
      | where             | scope        |
      | this conversation | conversation |
      | their defaults    | defaults     |

  @E27-6
  Scenario: a request granted always in a contaminated conversation is journaled as holding even when contaminated
    Given the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for their defaults
    When the model of "c" asks for the level "auto" on "files.write" because "the quarterly report"
    Then the journal records the request for "files.write" at the level "auto" answered "granted" for the scope "defaults"
    And the journal records the request's grant of "files.write" at the level "auto" for the scope "defaults" even when contaminated

  @E27-6
  Scenario: in incognito with the Audit log switch in effect, neither the request nor the call it grants is journaled
    Given incognito is on with the Audit log switch in effect
    And the user approves once
    When the model of "c" asks for the level "auto" on "files.write" because "a single file to write"
    And the model of "c" calls the tool "files.write"
    Then the call ends with "succeeded"
    And 1 validations have been requested
    And the journal holds no entry

  @E27-6
  Scenario: in incognito with the Audit log switch not in effect, the request and the call it grants are journaled
    Given incognito is on with the Audit log switch not in effect
    And the user approves once
    When the model of "c" asks for the level "auto" on "files.write" because "a single file to write"
    And the model of "c" calls the tool "files.write"
    Then the journal records the request for "files.write" at the level "auto" answered "granted" for the scope "once"
    And the journal records the call of "files.write" with the decision "granted" for the scope "once"
