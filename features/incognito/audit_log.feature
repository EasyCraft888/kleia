# language: en
@E15-2
Feature: Audit log switch
  While incognito is on with the Audit log switch in effect, tool calls run
  exactly as they do outside incognito: arguments are validated, the policy
  is applied, the user is asked to approve, the timeout and the untrusted
  marking hold. The only step that is suspended is the recording: nothing
  reaches the audit journal. With incognito off, or on with the Audit log
  switch not in effect, every call is journaled as usual.

  Background:
    Given these tools, each with the user's permission:
      | tool         | permission |
      | files.read   | auto       |
      | files.write  | confirm    |
      | files.delete | forbidden  |
      | files.search | auto       |

  Scenario Outline: a call in incognito with the Audit log switch in effect leaves the journal empty
    Given incognito is on with the Audit log switch in effect
    And <answer>
    When the model calls "<tool>"
    Then the call ends as "<status>"
    And the tool "<tool>" was run <runs> time(s)
    And <approvals> approval request(s) were made
    And the journal holds no entry

    Examples:
      | case      | tool         | answer                           | status    | runs | approvals |
      | auto      | files.read   | the user approves any request    | success   | 1    | 0         |
      | approved  | files.write  | the user approves any request    | success   | 1    | 1         |
      | forbidden | files.delete | the user approves any request    | forbidden | 0    | 0         |
      | rejected  | files.write  | the user rejects any request     | rejected  | 0    | 1         |

  Scenario: invalid arguments are still stopped in incognito and are not journaled
    Given the tool "files.search" expects arguments matching the schema:
      """json
      {"type":"object","required":["query"],"properties":{"query":{"type":"string"}}}
      """
    And incognito is on with the Audit log switch in effect
    When the model calls "files.search" with {}
    Then the call ends as "invalid_args"
    And the tool "files.search" was run 0 time(s)
    And the journal holds no entry

  Scenario Outline: every call is journaled when the Audit log switch is not in effect
    Given <state>
    And <answer>
    When the model calls "<tool>"
    Then the call ends as "<status>"
    And the journal holds one entry with the decision "<decision>" and the outcome "<outcome>"

    Examples:
      | state                                                     | tool         | answer                        | status    | decision  | outcome |
      | incognito is not turned on                                | files.read   | the user approves any request | success   | auto      | success |
      | incognito is not turned on                                | files.write  | the user approves any request | success   | approved  | success |
      | incognito is not turned on                                | files.delete | the user approves any request | forbidden | forbidden | not_run |
      | incognito is not turned on                                | files.write  | the user rejects any request  | rejected  | rejected  | not_run |
      | incognito is on with the Audit log switch not in effect   | files.read   | the user approves any request | success   | auto      | success |
      | incognito is on with the Audit log switch not in effect   | files.write  | the user approves any request | success   | approved  | success |
      | incognito is on with the Audit log switch not in effect   | files.delete | the user approves any request | forbidden | forbidden | not_run |
      | incognito is on with the Audit log switch not in effect   | files.write  | the user rejects any request  | rejected  | rejected  | not_run |

  Scenario: each call is recorded or not according to the incognito state at that moment
    Given incognito is on with the Audit log switch in effect
    And the model called "files.read"
    And the user switched incognito off
    When the model calls "files.read"
    Then the journal holds one entry with the decision "auto" and the outcome "success"

  Scenario: a journal that cannot be written does not fail a call that is not recorded
    Given the journal cannot be written
    And incognito is on with the Audit log switch in effect
    When the model calls "files.read"
    Then the call ends as "success"
    And the call returns no error
    And the journal holds no entry
