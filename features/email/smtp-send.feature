# language: en
@E10-3
Feature: Sending an email
  The assistant sends an email with the tool email.send: to, cc and bcc
  recipients, a subject and a plain-text body. The message leaves from one of
  the user's accounts (modules.email.accounts, kind imap_smtp), through the
  account's SMTP server over TLS, with the account's address as sender: the
  model never chooses the sender. Bcc recipients receive the message but
  never appear in its headers.

  Sending is an action on the world: by default it asks the user to confirm,
  nothing reaches the server before the user approves, and every call is
  journaled. An approval covers one email only: the window never offers "for
  this session", and a second email asks again. A conversation holding
  external content asks to confirm even when a rule of the user says "auto".

  When the model names no account, the only enabled account is filled in
  before the approval is asked, so the window shows the real sender; with
  several enabled accounts the model must name one.

  Background:
    Given the email module is enabled
    And the email account "work" for "alice@work.test" holds the messages:
      | from                   | subject         | date                 | seen |
      | Bob <bob@example.test> | Lunch on Friday | 2026-11-20T09:00:00Z | no   |
    And the account "work" sends as "alice.martin@work.test" through an SMTP server over TLS
    And the email sender's clock reads 2026-11-21T08:00:00Z

  Scenario: an email is sent only after the user approves it
    Given the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "cc": ["carol@example.test"], "bcc": ["dave@example.test"], "subject": "Lunch at the café", "body": "Hello Bob,\nSee you at the café on Friday — Alice"}
    When the user asks Kleia "Tell Bob I'll see him at the café"
    Then an approval was asked for "email.send" only
    And nothing had reached the SMTP server when the approval was asked
    And the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "bob@example.test", "carol@example.test" and "dave@example.test"
    And the sent message has the headers:
      | header  | value                  |
      | From    | alice.martin@work.test |
      | To      | bob@example.test       |
      | Cc      | carol@example.test     |
      | Subject | Lunch at the café      |
    And the sent message has no "Bcc" header
    And the sent message is dated 2026-11-21T08:00:00Z
    And the sent message is plain text in UTF-8, reading:
      """
      Hello Bob,
      See you at the café on Friday — Alice
      """
    And the model is told the email was sent to 3 recipients, with the Message-ID of the sent message
    And the journal records "email.send" as "approved" with the outcome "success"

  Scenario: an email the user refuses is not sent
    Given the user refuses the email
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" is refused by the user
    And the SMTP server received nothing
    And the journal records "email.send" as "rejected" with the outcome "not_run"

  Scenario: after reading an email, sending asks to confirm even under a rule set to auto
    Given the user's permission rules set "email.send" to "auto"
    And the model calls, one after the other:
      | tool       | arguments                                                                                       |
      | email.list | {}                                                                                              |
      | email.read | the message "Lunch on Friday"                                                                   |
      | email.send | {"account": "work", "to": ["bob@example.test"], "subject": "Re: Lunch", "body": "Friday it is."} |
    When the user asks Kleia "Answer Bob about lunch"
    Then an approval was asked for "email.send" only
    And the approval was asked because the conversation holds external content
    And the call to "email.send" succeeds
    And the SMTP server received 1 message

  Scenario: a recipient refused by the server stops the whole email
    Given the SMTP server refuses the recipient "ghost@example.test"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test", "ghost@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob and Ghost I'll see them on Friday"
    Then the call to "email.send" fails because a recipient was refused
    And the SMTP server received nothing

  Scenario: with two accounts, an email that names none is refused before any approval
    Given the email account "home" for "alice@home.test" holds the messages:
      | from                    | subject    | date                 | seen |
      | Erin <erin@home.test>   | Old photos | 2026-11-17T08:00:00Z | yes  |
    And the account "home" sends as "alice@home.test" through an SMTP server over TLS
    And the model calls "email.send" with {"to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" is refused as invalid, naming the accounts "home" and "work"
    And no approval was asked
    And the SMTP server received nothing
    And the journal records "email.send" as "none" with the outcome "not_run"

  Scenario: with one account, an email that names none is sent from it, shown in the approval
    Given the model calls "email.send" with {"to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the approval for "email.send" shows the account "work"
    And the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "bob@example.test"

  Scenario: an approval covers one email only, and a second email asks again
    Given the user approves every email for the session
    And the model calls, one after the other:
      | tool       | arguments                                                                                 |
      | email.send | {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "Friday?"}    |
      | email.send | {"account": "work", "to": ["carol@example.test"], "subject": "Lunch", "body": "Friday?"}  |
    When the user asks Kleia "Invite Bob and Carol to lunch, one email each"
    Then 2 approvals were asked for "email.send"
    And every approval for "email.send" offered only the scope "once"
    And the SMTP server received 2 messages
