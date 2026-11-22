# language: en
@E10-4
Feature: Inbox and reading view
  The "Emails" panel shows the user's mail without going through a
  conversation. Opening it lists the most recent messages of the inbox of
  every enabled account, merged newest first, each with its account and
  whether it is unread. Clicking a message reads it by the id the listing
  gave, "<account>:<message>": headers, the description of its attachments,
  and its text or its HTML exactly as sent — the interface renders the HTML
  sandboxed (ADR 0022). Reading in the panel never marks a message as read.

  What crosses to the interface is data and error codes, never human text:
  an account that does not answer is reported by its code, beside the
  others' messages.

  Background:
    Given the email module is enabled

  Scenario: the inbox lists two accounts merged newest first
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                    | subject          | date                 | seen |
      | Bob <bob@work.test>     | Quarterly report | 2026-11-18T09:00:00Z | yes  |
      | Carol <carol@work.test> | Budget review    | 2026-11-20T16:45:00Z | no   |
    And the email account "home" for "alice@home.test" holds the messages:
      | from                  | subject         | date                 | seen |
      | Dave <dave@home.test> | Lunch on Friday | 2026-11-19T12:30:00Z | no   |
    When the user opens the email panel
    Then the panel lists, in order:
      | account | from                    | subject          | date                 | seen |
      | work    | Carol <carol@work.test> | Budget review    | 2026-11-20T16:45:00Z | no   |
      | home    | Dave <dave@home.test>   | Lunch on Friday  | 2026-11-19T12:30:00Z | no   |
      | work    | Bob <bob@work.test>     | Quarterly report | 2026-11-18T09:00:00Z | yes  |
    And every message listed has an id that starts with its account and ":"
    And the panel reports no account error

  Scenario: an account that does not answer is reported by its code beside the others' messages
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the email account "home" for "alice@home.test" whose server is unreachable
    When the user opens the email panel
    Then the panel lists, in order:
      | account | from                | subject          | date                 | seen |
      | work    | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    And the panel reports the account "home" failing with the code "email.unreachable"

  Scenario: opening a message shows its headers, its attachments and its HTML as sent, and leaves it unread
    Given the email account "work" for "alice@work.test" holds the unread message "Quarterly report" from "Bob <bob@work.test>" to "Alice <alice@work.test>", dated 2026-11-20T09:00:00Z, with "contract.pdf" attached and the HTML body:
      """
      <p>Hello <b>Alice</b>.</p><script>alert("hi")</script><img src="https://tracker.test/pixel.gif">
      """
    And the user has opened the email panel
    When the user opens the message "Quarterly report"
    Then the panel shows the message:
      | account     | work                           |
      | from        | Bob <bob@work.test>            |
      | to          | Alice <alice@work.test>        |
      | subject     | Quarterly report               |
      | date        | 2026-11-20T09:00:00Z           |
      | attachments | contract.pdf (application/pdf) |
    And the panel receives the HTML body exactly as sent
    And the message "Quarterly report" of the account "work" is still unread on the server

  Scenario: a message of an account that is not configured is refused with its code
    Given the email account "work" for "alice@work.test" holds the messages:
      | from                | subject          | date                 | seen |
      | Bob <bob@work.test> | Quarterly report | 2026-11-20T09:00:00Z | no   |
    When the user opens the message with the id "travel:1"
    Then the panel is refused with the code "email.unknown_account" naming the account "travel"

  Scenario: without any configured account, the panel is told so by its code
    Given no email account is configured
    When the user opens the email panel
    Then the panel is refused with the code "email.no_account"
