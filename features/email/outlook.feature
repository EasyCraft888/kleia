# language: en
@E10-8
Feature: Reading and sending from an Outlook account
  An Outlook or Microsoft 365 account reaches its mail through Microsoft
  Graph, signed in with OAuth 2.0 on the Microsoft identity platform (ADR
  0027). The same tools (email.list, email.search, email.read, email.send),
  the same email panel and the same approval window work on it unchanged,
  beside the other accounts. Kleia only looks: it never changes an Outlook
  mailbox (no read mark, no move, no deletion) and never downloads an
  attachment to describe it. It asks Graph for immutable ids on every
  request, so that a message keeps its reference when it is moved.

  Graph searches with KQL and returns its matches in relevance order: Kleia
  sorts them itself, newest first. Graph cannot search by read state: an
  unread-only search keeps the unread messages among the 100 most recent
  matches, and tells the model that it searched only those.

  Exchange files what it sends in Sent Items itself: Kleia saves no copy.
  A reply is given to Graph as a MIME message, the only way to keep its
  In-Reply-To and References.

  Microsoft is faked on loopback: its token endpoint and Microsoft Graph
  over TLS. Nothing reaches the network.

  Background:
    Given the email module is enabled
    And Microsoft's sign-in, faked on loopback, knows the public client "kleia-entra" and the Microsoft account "alice@contoso.test"
    And the Outlook account "office" of "alice@contoso.test" was signed in from the settings with the client "kleia-entra"
    And the Outlook inbox of "alice@contoso.test" holds the messages:
      | id        | from                                | subject            | date                 | seen |
      | AAMkAGE1= | Bob <bob@example.test>              | Lunch on Friday    | 2026-11-20T10:00:00Z | no   |
      | AAMkAGE2= | Microsoft <no-reply@microsoft.test> | Welcome to Outlook | 2026-11-18T08:00:00Z | yes  |
      | AAMkAGE3= | Dana <dana@shop.test>               | Your invoice       | 2026-11-19T15:30:00Z | no   |

  Scenario: an Outlook account lists its inbox newest first through Graph, beside an IMAP one, changing nothing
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
      | account | from                                | subject            | date                 | seen |
      | office  | Bob <bob@example.test>              | Lunch on Friday    | 2026-11-20T10:00:00Z | no   |
      | work    | Carol <carol@work.test>             | Budget 2027        | 2026-11-20T09:00:00Z | yes  |
      | office  | Dana <dana@shop.test>               | Your invoice       | 2026-11-19T15:30:00Z | no   |
      | office  | Microsoft <no-reply@microsoft.test> | Welcome to Outlook | 2026-11-18T08:00:00Z | yes  |
    And the call to "email.read" succeeds
    And the model reads a message from "Bob <bob@example.test>" with the subject "Lunch on Friday" and the text "Hello Alice."
    And the conversation is contaminated by the content of "email.read"
    And "Lunch on Friday" is still unread in its Outlook mailbox
    And every request to Microsoft Graph asked for immutable ids
    And Microsoft Graph was asked to change nothing

  Scenario Outline: email.search finds the Outlook messages that match every criterion, newest first
    Given the model calls "email.search" with <arguments>
    When the user asks Kleia "Find it"
    Then the call to "email.search" succeeds
    And the model sees only the subjects <subjects>
    And the model is told of no search limit
    And Microsoft Graph was asked to change nothing

    Examples:
      | arguments                                       | subjects                                                  |
      | {"text": "invoice"}                             | "Your invoice"                                            |
      | {"from": "bob@example.test"}                    | "Lunch on Friday"                                         |
      | {"since": "2026-11-19", "before": "2026-11-20"} | "Your invoice"                                            |
      | {"since": "2026-11-18"}                         | "Lunch on Friday", "Your invoice", "Welcome to Outlook"   |

  Scenario: an unread-only search keeps the unread among the 100 most recent matches, and tells the model so
    Given the Outlook inbox of "alice@contoso.test" also holds 100 read messages "Invoice reminder", received before "Your invoice", and the unread message "Unpaid invoice", received before them
    And the model calls "email.search" with {"text": "invoice", "unread": true}
    When the user asks Kleia "Any invoice I have not read?"
    Then the call to "email.search" succeeds
    And the model sees only the subjects "Your invoice"
    And the model is told it searched only the 100 most recent matches of the account "office"
    And Microsoft Graph was asked to change nothing

  Scenario: the email panel opens an Outlook message and describes its attachment without downloading it
    Given the Outlook inbox of "alice@contoso.test" also holds the unread message "Contract" from "Erin <erin@law.test>", dated 2026-11-21T07:00:00Z, with "contract.pdf" attached and the HTML body:
      """
      <p>Please sign the <b>contract</b> before Friday.</p>
      """
    And the user has opened the email panel
    When the user opens the message "Contract"
    Then the panel reports no account error
    And the panel lists, in order:
      | account | from                                | subject            | date                 | seen |
      | office  | Erin <erin@law.test>                | Contract           | 2026-11-21T07:00:00Z | no   |
      | office  | Bob <bob@example.test>              | Lunch on Friday    | 2026-11-20T10:00:00Z | no   |
      | office  | Dana <dana@shop.test>               | Your invoice       | 2026-11-19T15:30:00Z | no   |
      | office  | Microsoft <no-reply@microsoft.test> | Welcome to Outlook | 2026-11-18T08:00:00Z | yes  |
    And the panel shows the message:
      | account     | office                         |
      | from        | Erin <erin@law.test>           |
      | to          | alice@contoso.test             |
      | subject     | Contract                       |
      | date        | 2026-11-21T07:00:00Z           |
      | attachments | contract.pdf (application/pdf) |
    And the panel receives the HTML body of "Contract" exactly as Outlook holds it
    And Microsoft Graph was asked for no attachment content
    And "Contract" is still unread in its Outlook mailbox
    And every request to Microsoft Graph asked for immutable ids
    And Microsoft Graph was asked to change nothing

  Scenario: a reply from an Outlook account is given to Graph once, as MIME, threaded, and no copy is saved
    Given the Outlook message "Lunch on Friday" carries the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
      | References | <lunch-1@example.test> |
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then an approval was asked for "email.send" only
    And the approval for "email.send" shows the sender address "alice@contoso.test"
    And the call to "email.send" succeeds
    And Microsoft Graph was given one MIME message to send
    And the MIME message given to Microsoft Graph has the headers:
      | header      | value                                         |
      | From        | alice@contoso.test                            |
      | To          | bob@example.test                              |
      | Subject     | Re: Lunch on Friday                           |
      | In-Reply-To | <lunch-3@example.test>                        |
      | References  | <lunch-1@example.test> <lunch-3@example.test> |
    And the model is told the email was sent, and its copy "skipped"
    And the model is told the Message-ID of the message given to Microsoft Graph
    And every request to Microsoft Graph asked for immutable ids
    And Microsoft Graph was asked to change nothing
