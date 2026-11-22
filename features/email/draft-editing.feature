# language: en
@E10-5
Feature: Editing an email draft before it is sent
  When the assistant asks to send an email, the approval window shows the
  draft: the sender address, read-only, and the recipients (to, cc, bcc), the
  subject and the body, which the user may edit before approving.

  What the user approves is checked again before anything leaves: an edited
  draft must still be a valid email (valid addresses, at least one
  recipient), and the sending account cannot be changed in the window. A
  refused edit sends nothing. An accepted edit is the version that is sent,
  and the model is told the user edited the arguments, with the ones the
  email was sent with. Approving the proposal as it stands is not an edit.

  Background:
    Given the email module is enabled
    And the email account "work" for "alice@work.test" holds the messages:
      | from                   | subject         | date                 | seen |
      | Bob <bob@example.test> | Lunch on Friday | 2026-11-20T09:00:00Z | no   |
    And the account "work" sends as "alice.martin@work.test" through an SMTP server over TLS
    And the email sender's clock reads 2026-11-21T08:00:00Z
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}

  Scenario: the approval window shows the draft with the real sender address
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the approval for "email.send" opens the email draft view
    And the approval for "email.send" shows the sender address "alice.martin@work.test"

  Scenario: the edited draft is the one that is sent, and the model is told
    Given the user approves the email after editing it to {"account": "work", "to": ["carol@example.test"], "cc": ["dave@example.test"], "subject": "Lunch", "body": "See you on Saturday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "carol@example.test" and "dave@example.test"
    And the sent message is plain text in UTF-8, reading:
      """
      See you on Saturday.
      """
    And the model is next told the user edited the arguments, the email having been sent with {"account": "work", "to": ["carol@example.test"], "cc": ["dave@example.test"], "subject": "Lunch", "body": "See you on Saturday."}

  Scenario: approving the proposal as it stands is not reported as an edit
    Given the user approves the email, sending back the proposed arguments unchanged
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "bob@example.test"
    And the model is next told the email was sent, with no note of an edit

  Scenario: an edit that changes the sending account is refused, and nothing is sent
    Given the email account "home" for "alice@home.test" holds the messages:
      | from                  | subject    | date                 | seen |
      | Erin <erin@home.test> | Old photos | 2026-11-17T08:00:00Z | yes  |
    And the account "home" sends as "alice@home.test" through an SMTP server over TLS
    And the user approves the email after editing it to {"account": "home", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" is refused as invalid, naming the argument "account"
    And the SMTP server received nothing
    And the journal records "email.send" as "approved" with the outcome "not_run"

  Scenario: an edit with an invalid address is refused, and nothing is sent
    Given the user approves the email after editing it to {"account": "work", "to": ["bob@example.test", "not-an-address"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" is refused as invalid, naming the argument "to"
    And the SMTP server received nothing
    And the journal records "email.send" as "approved" with the outcome "not_run"

  Scenario: an edit that removes every recipient is refused, and nothing is sent
    Given the user approves the email after editing it to {"account": "work", "to": [], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" is refused as invalid, naming the problem "no recipient"
    And the SMTP server received nothing
