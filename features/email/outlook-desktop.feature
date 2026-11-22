# language: en
@E10-12
Feature: Reading and sending through classic Outlook on Windows
  On Windows, an account can be one of the accounts of classic Outlook, the
  desktop app installed on the machine (ADR 0029). Kleia reaches it through
  Outlook's COM automation: the same closed set of embedded scripts as for
  Apple Mail, run by PowerShell, given their arguments as JSON data, never
  as script text. The same tools (email.list, email.search, email.read,
  email.send), the same email panel and the same approval window work on it
  unchanged, beside the other accounts. Sending is still confirmed by
  default and journaled.

  One Kleia account is one Outlook account, stored by the StoreID of its
  delivery store. A search scans the 500 most recent messages of the inbox,
  and the model is told so. Outlook files what it sends itself: Kleia saves
  no copy. A reply goes through Outlook's own Reply, to the original found
  by its Message-ID: when the original is no longer there, nothing is sent.

  When the user denies Kleia access in Outlook's programmatic-access
  warning, the account fails with its own code, and the other accounts still
  answer.

  Classic Outlook is faked behind the automation bridge: no real Outlook
  runs, no COM object is created, no PowerShell is started.

  Background:
    Given the email module is enabled
    And classic Outlook is installed on this Windows computer and holds the accounts:
      | name     | store id                                 | address         |
      | Work     | 0000000038A1BB1005E5101AA1BB08002B2A56C2 | alice@corp.test |
      | Personal | 00000000F2C4D10A9B1D3A8E6F2C4D105D1C2B7E | alice@home.test |
    And the classic Outlook account "pc" was added from the settings for the Outlook account of "alice@corp.test"
    And the classic Outlook inbox of "alice@corp.test" holds the messages:
      | from                   | subject         | date                 | seen |
      | Bob <bob@example.test> | Lunch on Friday | 2026-11-20T10:00:00Z | no   |
      | IT <it@corp.test>      | Password policy | 2026-11-18T08:00:00Z | yes  |
      | Dana <dana@shop.test>  | Your invoice    | 2026-11-19T15:30:00Z | no   |

  Scenario: a classic Outlook account lists its inbox newest first through the app, beside an IMAP one
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                    | subject     | date                 | seen |
      | Carol <carol@work.test> | Budget 2027 | 2026-11-20T09:00:00Z | yes  |
    And the model calls, one after the other:
      | tool       | arguments                     |
      | email.list | {}                            |
      | email.read | the message "Lunch on Friday" |
    When the user asks Kleia "What is new in my mail?"
    Then the call to "email.list" succeeds
    And the model sees no account error
    And the model sees the messages, in order:
      | account | from                    | subject         | date                 | seen |
      | pc      | Bob <bob@example.test>  | Lunch on Friday | 2026-11-20T10:00:00Z | no   |
      | work    | Carol <carol@work.test> | Budget 2027     | 2026-11-20T09:00:00Z | yes  |
      | pc      | Dana <dana@shop.test>   | Your invoice    | 2026-11-19T15:30:00Z | no   |
      | pc      | IT <it@corp.test>       | Password policy | 2026-11-18T08:00:00Z | yes  |
    And the call to "email.read" succeeds
    And the model reads a message from "Bob <bob@example.test>" with the subject "Lunch on Friday" and the text "Hello Alice."
    And the conversation is contaminated by the content of "email.read"

  Scenario: a search scans the 500 most recent messages of a classic Outlook account, and tells the model so
    Given the classic Outlook inbox of "alice@corp.test" also holds 500 read messages "Weekly newsletter", received before "Your invoice", and the message "Old invoice", received before them
    And the model calls "email.search" with {"text": "invoice"}
    When the user asks Kleia "Find my invoices"
    Then the call to "email.search" succeeds
    And the model sees only the subjects "Your invoice"
    And the model is told it searched only the 500 most recent messages of the account "pc"

  Scenario: a new email from a classic Outlook account is sent by Outlook once the user approves it, and journaled
    Given the model calls "email.send" with {"account": "pc", "to": ["bob@example.test"], "subject": "Lunch?", "body": "Are you free on Friday?"}
    When the user asks Kleia "Ask Bob about lunch"
    Then an approval was asked for "email.send" only
    And the approval for "email.send" shows the sender address "alice@corp.test"
    And the call to "email.send" succeeds
    And classic Outlook sent one new message from the Outlook account "Work" to "bob@example.test", about "Lunch?", reading "Are you free on Friday?"
    And the model is told the email was sent, and its copy "skipped"
    And the model is told no Message-ID
    And the journal records "email.send" as "approved" with the outcome "success"

  Scenario: a reply from a classic Outlook account goes through Outlook's own Reply, to the original found by its Message-ID
    Given the classic Outlook message "Lunch on Friday" carries the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
      | References | <lunch-1@example.test> |
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then an approval was asked for "email.send" only
    And the approval for "email.send" shows a reply to "Bob", about "Lunch on Friday", sent 2026-11-20T10:00:00Z
    And the call to "email.send" succeeds
    And classic Outlook sent one reply, made with its own Reply, to the message "<lunch-3@example.test>" of the Outlook account "Work", to "bob@example.test", reading "Friday it is."
    And the model is told the email was sent, and its copy "skipped"
    And the journal records "email.send" as "approved" with the outcome "success"

  Scenario: a reply whose original left classic Outlook while the user approved it is refused, and nothing is sent
    Given the classic Outlook message "Lunch on Friday" carries the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
    And the message "Lunch on Friday" is deleted from classic Outlook while the user approves the reply
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" fails because the email was refused, and nothing was sent
    And classic Outlook sent nothing
    And the journal records "email.send" as "approved" with the outcome "error"

  Scenario: when the user denies Kleia access in Outlook's warning, the account fails with its own code, and the other accounts are listed
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                    | subject     | date                 | seen |
      | Carol <carol@work.test> | Budget 2027 | 2026-11-20T09:00:00Z | yes  |
    And the user denies Kleia access in Outlook's programmatic-access warning
    When the user opens the email panel
    Then the panel reports the account "pc" failing with the code "email.automation_denied"
    And the panel lists "Budget 2027" from the account "work"
