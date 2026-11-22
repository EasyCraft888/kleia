# language: en
@E10-9
Feature: Reading and sending through Apple Mail
  On a Mac, an account can be one of the accounts of Apple Mail, the mail
  app installed on the machine (ADR 0029). Kleia reaches it through the
  app's automation interface: a closed set of scripts embedded in Kleia,
  given their arguments as JSON data, never as script text. The same tools
  (email.list, email.search, email.read, email.send), the same email panel
  and the same approval window work on it unchanged, beside the other
  accounts. Sending is still confirmed by default and journaled.

  One Kleia account is one Mail account, stored by the stable id Apple Mail
  gives it. A search scans the 500 most recent messages of the mailbox, and
  the model is told so. Apple Mail files what it sends itself: Kleia saves
  no copy. A reply goes through the app's own reply, to the original found
  by its Message-ID among those 500 messages: when the original is no
  longer there, nothing is sent.

  When macOS refuses Kleia the control of Mail, when Mail is no longer
  available on the computer, or when the Mail account behind a Kleia
  account was removed from the app, the account fails with its own code,
  and the other accounts still answer.

  Apple Mail is faked behind the automation bridge: no real mail app runs,
  no Apple event is sent.

  Background:
    Given the email module is enabled
    And Apple Mail is installed on this Mac and holds the accounts:
      | name   | id                                   | address           |
      | iCloud | 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10 | alice@icloud.test |
      | Home   | 9A4F6E21-7C3B-4D58-A0E2-6B9C1D3F5E87 | alice@home.test   |
    And the Apple Mail account "mac" was added from the settings for the Mail account of "alice@icloud.test"
    And the Apple Mail inbox of "alice@icloud.test" holds the messages:
      | from                        | subject           | date                 | seen |
      | Bob <bob@example.test>      | Lunch on Friday   | 2026-11-20T10:00:00Z | no   |
      | Apple <no-reply@apple.test> | Welcome to iCloud | 2026-11-18T08:00:00Z | yes  |
      | Dana <dana@shop.test>       | Your invoice      | 2026-11-19T15:30:00Z | no   |

  Scenario: an Apple Mail account lists its inbox newest first through the app, beside an IMAP one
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
      | account | from                        | subject           | date                 | seen |
      | mac     | Bob <bob@example.test>      | Lunch on Friday   | 2026-11-20T10:00:00Z | no   |
      | work    | Carol <carol@work.test>     | Budget 2027       | 2026-11-20T09:00:00Z | yes  |
      | mac     | Dana <dana@shop.test>       | Your invoice      | 2026-11-19T15:30:00Z | no   |
      | mac     | Apple <no-reply@apple.test> | Welcome to iCloud | 2026-11-18T08:00:00Z | yes  |
    And the call to "email.read" succeeds
    And the model reads a message from "Bob <bob@example.test>" with the subject "Lunch on Friday" and the text "Hello Alice."
    And the conversation is contaminated by the content of "email.read"

  Scenario: a search scans the 500 most recent messages of an Apple Mail account, and tells the model so
    Given the Apple Mail inbox of "alice@icloud.test" also holds 500 read messages "Weekly newsletter", received before "Your invoice", and the message "Old invoice", received before them
    And the model calls "email.search" with {"text": "invoice"}
    When the user asks Kleia "Find my invoices"
    Then the call to "email.search" succeeds
    And the model sees only the subjects "Your invoice"
    And the model is told it searched only the 500 most recent messages of the account "mac"

  Scenario: a new email from an Apple Mail account is sent by the app once the user approves it, and journaled
    Given the model calls "email.send" with {"account": "mac", "to": ["bob@example.test"], "subject": "Lunch?", "body": "Are you free on Friday?"}
    When the user asks Kleia "Ask Bob about lunch"
    Then an approval was asked for "email.send" only
    And the approval for "email.send" shows the sender address "alice@icloud.test"
    And the call to "email.send" succeeds
    And Apple Mail sent one new message from the Mail account "iCloud" to "bob@example.test", about "Lunch?", reading "Are you free on Friday?"
    And the model is told the email was sent, and its copy "skipped"
    And the model is told no Message-ID
    And the journal records "email.send" as "approved" with the outcome "success"

  Scenario: a reply from an Apple Mail account goes through the app's own reply, to the original found by its Message-ID
    Given the Apple Mail message "Lunch on Friday" carries the headers:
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
    And Apple Mail sent one reply, without opening a window, to the message "<lunch-3@example.test>" of the Mail account "iCloud", to "bob@example.test", reading "Friday it is."
    And the model is told the email was sent, and its copy "skipped"
    And the journal records "email.send" as "approved" with the outcome "success"

  Scenario: a reply whose original left Apple Mail while the user approved it is refused, and nothing is sent
    Given the Apple Mail message "Lunch on Friday" carries the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
    And the message "Lunch on Friday" is deleted from Apple Mail while the user approves the reply
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" fails because the email was refused, and nothing was sent
    And Apple Mail sent nothing
    And the journal records "email.send" as "approved" with the outcome "error"

  Scenario Outline: an Apple Mail account Kleia cannot reach fails with its own code, and the accounts that still answer are listed
    Given the Apple Mail account "home" was added from the settings for the Mail account of "alice@home.test"
    And the Apple Mail inbox of "alice@home.test" holds the message "Dinner on Saturday"
    And the email account "work" for "alice@work.test" holds the messages:
      | from                    | subject     | date                 | seen |
      | Carol <carol@work.test> | Budget 2027 | 2026-11-20T09:00:00Z | yes  |
    And <what happened>
    When the user opens the email panel
    Then the panel reports the account "mac" failing with the code "<code>"
    And <the other Apple Mail account>
    And the panel lists "Budget 2027" from the account "work"

    Examples:
      | what happened                                      | code                      | the other Apple Mail account                                                          |
      | macOS refuses Kleia the control of Apple Mail      | email.automation_denied   | the panel reports the account "home" failing with the code "email.automation_denied" |
      | Apple Mail is no longer available on this computer | email.app_unavailable     | the panel reports the account "home" failing with the code "email.app_unavailable"   |
      | the Mail account "iCloud" was removed from Apple Mail | email.app_account_missing | the panel lists "Dinner on Saturday" from the account "home"                        |
