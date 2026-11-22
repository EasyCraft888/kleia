# language: en
@E10-7
Feature: Reading and sending from a Gmail account
  A Gmail account reaches its mail through the Gmail API, signed in with
  OAuth 2.0 (ADR 0020). The same tools (email.list, email.search,
  email.read, email.send), the same email panel and the same approval
  window work on it unchanged, beside the other accounts. Kleia only looks:
  it never changes a Gmail mailbox (no label, no read mark, no deletion)
  and never downloads an attachment to describe it.

  Gmail files what it sends in the Sent folder itself: Kleia saves no copy.
  A reply lands in the original's thread, in Gmail as for the recipient:
  the message carries In-Reply-To and References, and is sent in the
  original's Gmail thread.

  Google is faked on loopback: its token endpoint and the Gmail API over
  TLS. Nothing reaches the network.

  Background:
    Given the email module is enabled
    And Google's sign-in, faked on loopback, knows the client "kleia-desktop" with the secret "client-secret-1" and the Google account "alice@gmail.test"
    And the Gmail account "perso" of "alice@gmail.test" was signed in from the settings with the client "kleia-desktop"
    And the Gmail mailbox of "alice@gmail.test" holds the messages:
      | id    | thread    | from                                   | subject          | date                 | seen |
      | 18c1a | t-welcome | Google <no-reply@accounts.google.test> | Welcome to Gmail | 2026-11-18T08:00:00Z | yes  |
      | 18c2b | t-invoice | Dana <dana@shop.test>                  | Your invoice     | 2026-11-19T15:30:00Z | no   |
      | 18c3c | t-lunch   | Bob <bob@example.test>                 | Lunch on Friday  | 2026-11-20T10:00:00Z | no   |

  Scenario: the email tools list and read a Gmail account beside an IMAP one, newest first, changing nothing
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
      | account | from                                   | subject          | date                 | seen |
      | perso   | Bob <bob@example.test>                 | Lunch on Friday  | 2026-11-20T10:00:00Z | no   |
      | work    | Carol <carol@work.test>                | Budget 2027      | 2026-11-20T09:00:00Z | yes  |
      | perso   | Dana <dana@shop.test>                  | Your invoice     | 2026-11-19T15:30:00Z | no   |
      | perso   | Google <no-reply@accounts.google.test> | Welcome to Gmail | 2026-11-18T08:00:00Z | yes  |
    And the call to "email.read" succeeds
    And the model reads a message from "Bob <bob@example.test>" with the subject "Lunch on Friday" and the text "Hello Alice."
    And the conversation is contaminated by the content of "email.read"
    And "Lunch on Friday" is still unread in its Gmail mailbox
    And the Gmail API was asked to change nothing

  Scenario Outline: email.search finds the Gmail messages that match every criterion
    Given the model calls "email.search" with <arguments>
    When the user asks Kleia "Find it"
    Then the call to "email.search" succeeds
    And the model sees only the subjects <subjects>
    And the Gmail API was asked to change nothing

    Examples:
      | arguments                                       | subjects                          |
      | {"text": "invoice"}                             | "Your invoice"                    |
      | {"from": "bob@example.test"}                    | "Lunch on Friday"                 |
      | {"since": "2026-11-19", "before": "2026-11-20"} | "Your invoice"                    |
      | {"unread": true}                                | "Lunch on Friday", "Your invoice" |

  Scenario: the email panel opens a Gmail message and describes its attachment without downloading it
    Given the Gmail mailbox of "alice@gmail.test" also holds the unread message "Contract" from "Erin <erin@law.test>", dated 2026-11-21T07:00:00Z, with "contract.pdf" attached and the HTML body:
      """
      <p>Please sign the <b>contract</b> before Friday.</p>
      """
    And the user has opened the email panel
    When the user opens the message "Contract"
    Then the panel reports no account error
    And the panel lists, in order:
      | account | from                                   | subject          | date                 | seen |
      | perso   | Erin <erin@law.test>                   | Contract         | 2026-11-21T07:00:00Z | no   |
      | perso   | Bob <bob@example.test>                 | Lunch on Friday  | 2026-11-20T10:00:00Z | no   |
      | perso   | Dana <dana@shop.test>                  | Your invoice     | 2026-11-19T15:30:00Z | no   |
      | perso   | Google <no-reply@accounts.google.test> | Welcome to Gmail | 2026-11-18T08:00:00Z | yes  |
    And the panel shows the message:
      | account     | perso                          |
      | from        | Erin <erin@law.test>           |
      | to          | alice@gmail.test               |
      | subject     | Contract                       |
      | date        | 2026-11-21T07:00:00Z           |
      | attachments | contract.pdf (application/pdf) |
    And the panel receives the HTML body of "Contract" exactly as Gmail holds it
    And the Gmail API was asked for no attachment
    And "Contract" is still unread in its Gmail mailbox
    And the Gmail API was asked to change nothing

  Scenario: a reply from a Gmail account is sent once through Gmail, in the original's thread, and no copy is saved
    Given the Gmail message "Lunch on Friday" carries the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
      | References | <lunch-1@example.test> |
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then an approval was asked for "email.send" only
    And the approval for "email.send" shows the sender address "alice@gmail.test"
    And the call to "email.send" succeeds
    And Gmail was given one message to send, in the thread "t-lunch"
    And the message given to Gmail has the headers:
      | header      | value                                         |
      | From        | alice@gmail.test                              |
      | To          | bob@example.test                              |
      | Subject     | Re: Lunch on Friday                           |
      | In-Reply-To | <lunch-3@example.test>                        |
      | References  | <lunch-1@example.test> <lunch-3@example.test> |
    And the model is told the email was sent, and its copy "skipped"
    And the model is told the Message-ID of the message given to Gmail
    And the Gmail API was asked to change nothing
