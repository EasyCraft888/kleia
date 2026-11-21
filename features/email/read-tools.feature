# language: en
@E10-2
Feature: Email read and search tools
  The assistant reads the user's mail with three tools: email.list,
  email.search and email.read. The user may configure several accounts
  (modules.email.accounts, ADR 0012); each account's password is in the
  secret store under module/email/accounts/<account>/password. When the
  model names no account, the tools ask every enabled account and merge the
  answers newest first, cut to the limit. An account that does not answer is
  reported next to the others' results. A message is read by the id the
  listing gave, "<account>:<message>".

  Mail is external content: a result of these tools contaminates the
  conversation. The tools only look and never mark a message as read, so by
  default they run without approval, even in a contaminated conversation. A
  rule set by the user still applies.

  Background:
    Given the email module is enabled

  Scenario: listing two accounts merges them newest first
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                    | subject          | date                 | seen |
      | Bob <bob@work.test>     | Quarterly report | 2026-11-18T09:00:00Z | yes  |
      | Carol <carol@work.test> | Budget review    | 2026-11-20T16:45:00Z | no   |
    And the email account "home" for "alice@home.test" holds the messages:
      | from                  | subject         | date                 | seen |
      | Erin <erin@home.test> | Old photos      | 2026-11-17T08:00:00Z | yes  |
      | Dave <dave@home.test> | Lunch on Friday | 2026-11-19T12:30:00Z | no   |
    And the model calls "email.list" with {"limit": 3}
    When the user asks Kleia "What is new in my mail?"
    Then the call to "email.list" succeeds
    And the model sees the messages, in order:
      | account | from                    | subject          | date                 | seen |
      | work    | Carol <carol@work.test> | Budget review    | 2026-11-20T16:45:00Z | no   |
      | home    | Dave <dave@home.test>   | Lunch on Friday  | 2026-11-19T12:30:00Z | no   |
      | work    | Bob <bob@work.test>     | Quarterly report | 2026-11-18T09:00:00Z | yes  |
    And the model sees no account error

  Scenario: an account that does not answer is reported beside the others' messages
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the email account "home" for "alice@home.test" whose server is unreachable
    And the model calls "email.list" with {}
    When the user asks Kleia "What is new in my mail?"
    Then the call to "email.list" succeeds
    And the model sees the messages, in order:
      | account | from                | subject          | date                 | seen |
      | work    | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the model sees the account "home" failing with "email: server unreachable"

  Scenario: a message is read by the id the listing gave, and the conversation is contaminated
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the model calls, one after the other:
      | tool       | arguments                      |
      | email.list | {}                             |
      | email.read | the message "Quarterly report" |
    When the user asks Kleia "Read me the quarterly report"
    Then the id the model was given for "Quarterly report" starts with "work:"
    And the call to "email.read" succeeds
    And the model reads a message from "Bob <bob@work.test>" with the subject "Quarterly report" and the text "Hello Alice."
    And the conversation is contaminated by the content of "email.read"

  Scenario: reading a message leaves it unread on the server
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the model calls, one after the other:
      | tool       | arguments                      |
      | email.list | {}                             |
      | email.read | the message "Quarterly report" |
    When the user asks Kleia "Read me the quarterly report"
    Then the call to "email.read" succeeds
    And the message "Quarterly report" of the account "work" is still unread on the server

  Scenario: search by text and dates, since inclusive and before exclusive, across accounts
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                    | subject          | date                 | seen |
      | Bob <bob@work.test>     | Invoice October  | 2026-10-20T12:00:00Z | yes  |
      | Bob <bob@work.test>     | Invoice November | 2026-11-19T12:00:00Z | no   |
      | Carol <carol@work.test> | Team lunch       | 2026-11-19T12:00:00Z | no   |
    And the email account "home" for "alice@home.test" holds the messages:
      | from                    | subject          | date                 | seen |
      | Shop <shop@home.test>   | Your invoice     | 2026-11-18T12:00:00Z | no   |
      | Shop <shop@home.test>   | Invoice paid     | 2026-11-21T12:00:00Z | yes  |
    And the model calls "email.search" with {"text": "invoice", "since": "2026-11-18", "before": "2026-11-21"}
    When the user asks Kleia "Find my invoices of this week"
    Then the call to "email.search" succeeds
    And the model sees the messages, in order:
      | account | from                  | subject          | date                 | seen |
      | work    | Bob <bob@work.test>   | Invoice November | 2026-11-19T12:00:00Z | no   |
      | home    | Shop <shop@home.test> | Your invoice     | 2026-11-18T12:00:00Z | no   |

  Scenario: an account that is not configured is refused, naming the enabled ones
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the email account "home" for "alice@home.test" holds the messages:
      | from                  | subject         | date                 | seen |
      | Dave <dave@home.test> | Lunch on Friday | 2026-11-19T12:30:00Z | no   |
    And the model calls "email.list" with {"account": "travel"}
    When the user asks Kleia "What is new in my travel mail?"
    Then the call to "email.list" is refused as invalid, naming the accounts "home" and "work"

  Scenario: without any configured account, the tools say so
    Given no email account is configured
    And the model calls "email.list" with {}
    When the user asks Kleia "What is new in my mail?"
    Then the call to "email.list" fails because no email account is configured

  Scenario: the read tools run without approval by default, even in a contaminated conversation
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the conversation already holds external content
    And the model calls, one after the other:
      | tool         | arguments                      |
      | email.list   | {}                             |
      | email.search | {"text": "report"}             |
      | email.read   | the message "Quarterly report" |
    When the user asks Kleia "Read me the quarterly report"
    Then the calls to "email.list", "email.search" and "email.read" succeed
    And no approval was asked

  Scenario: a user rule that asks to confirm email.read is applied
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the user's permission rules set "email.read" to "confirm"
    And the model calls, one after the other:
      | tool       | arguments                      |
      | email.list | {}                             |
      | email.read | the message "Quarterly report" |
    When the user asks Kleia "Read me the quarterly report"
    Then an approval was asked for "email.read" only
    And the call to "email.read" succeeds
