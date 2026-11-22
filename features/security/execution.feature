# language: en
Feature: Full run of a Command
  Execute always goes through the same steps, in the same order: integrity,
  arguments, permission, refusal if forbidden, validation if to be
  confirmed, run with a timeout, journal whatever the outcome, marking of an
  untrusted result.

  Background:
    Given a rule "files.read" at level "auto"
    And a rule "files.write" at level "confirm"
    And a rule "files.delete" at level "forbidden"
    And a read-only tool "files.read"
    And a side-effect tool "files.write"
    And a side-effect tool "files.delete"

  @E2-6
  Scenario: a tool to confirm goes through validation, the run, then the journal
    Given the user approves
    When the model calls the tool "files.write"
    Then the call ends with "succeeded"
    And the steps run in order:
      | validation         |
      | run of files.write |
      | journal            |

  @E2-6
  Scenario: a forbidden tool is neither validated nor run, but it is journaled
    When the model calls the tool "files.delete"
    Then the call ends with "forbidden"
    And the steps run in order:
      | journal |

  @E2-6
  Scenario: a refusal is sent back to the model with the user's note
    Given the user refuses with the note "use the Drafts folder instead"
    When the model calls the tool "files.write"
    Then the call ends with "rejected"
    And the model receives a message containing "use the Drafts folder instead"
    And the tool "files.write" is not run

  @E2-6
  Scenario: without an answer from the user, the request counts as a refusal
    Given the user does not answer
    When the model calls the tool "files.write"
    Then the call ends with "rejected"
    And the tool "files.write" is not run

  @E2-6
  Scenario Outline: every outcome leaves an entry in the journal
    Given <situation>
    When the model calls the tool "<tool>" with <arguments>
    Then the call ends with "<status>"
    And the journal records the call with the decision "<decision>" and the outcome "<journal>"

    Examples:
      | situation                                                    | tool         | arguments | status            | decision  | journal   |
      | the tool "files.read" responds "content"                     | files.read   | {}        | succeeded         | auto      | success   |
      | the tool "files.read" fails with the error "unreadable disk" | files.read   | {}        | failed            | auto      | error     |
      | the tool "files.read" takes longer than the timeout          | files.read   | {}        | timed out         | auto      | timed out |
      | the user approves                                            | files.write  | {}        | succeeded         | approved  | success   |
      | the user refuses                                             | files.write  | {}        | rejected          | rejected  | not run   |
      | the user approves                                            | files.delete | {}        | forbidden         | forbidden | not run   |
      | the user approves                                            | files.read   | [1]       | invalid arguments | none      | not run   |

  @E2-6
  Scenario: the timeout interrupts a tool that takes too long
    Given the tool "files.read" takes longer than the timeout
    When the model calls the tool "files.read"
    Then the call ends with "timed out"
    And the model receives a message containing "maximum delay exceeded"

  @E2-6
  Scenario: cancellation by the user interrupts the running tool
    When the model calls the tool "files.read" and the user cancels during the run
    Then the call ends with "cancelled"
    And the journal records the call with the decision "auto" and the outcome "cancelled"

  @E2-6
  Scenario: an untrusted result is marked only if the tool ran
    Given a rule "web.*" at level "confirm"
    And a read-only tool "web.fetch" whose output is untrusted
    And the user refuses
    When the model calls the tool "web.fetch"
    Then the call ends with "rejected"
    And the result is not marked untrusted
