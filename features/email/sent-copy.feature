# language: en
@E10-11
Feature: Keeping a copy of a sent email in the Sent folder
  Once email.send has sent an email through an account's SMTP server, the
  assistant saves the user's own copy of it in the account's Sent folder on
  the IMAP server, marked as read: the message exactly as it was sent, plus
  its Bcc header, which never leaves with the email. An account whose server
  already keeps a copy of what it sends says so (smtp.savesSentCopy), and
  nothing is saved for it.

  The Sent folder is the mailbox the server marks as Sent (special-use
  \Sent); a server that marks none, or does not support special-use
  mailboxes, gets the account's fallback name (imap.sentMailbox, "Sent" by
  default), matched exactly. A missing folder is never created.

  The copy comes after the email: a copy that fails never makes a sent email
  unsent. The call succeeds, the model is told the email was sent and the
  copy failed, with the reason, and the journal records the warning code
  email.sent_copy_failed. An email that was not sent, or may not have been,
  is never copied. The journal keeps a digest of the arguments, never the
  recipients or the subject.

  Saving the copy is the only time Kleia writes to a mailbox.

  Background:
    Given the email module is enabled
    And the email account "work" for "alice@work.test" holds the messages:
      | from                   | subject         | date                 | seen |
      | Bob <bob@example.test> | Lunch on Friday | 2026-11-20T09:00:00Z | no   |
    And the account "work" sends as "alice.martin@work.test" through an SMTP server over TLS
    And the email sender's clock reads 2026-11-21T08:00:00Z

  Scenario: a sent email is saved in the Sent folder
    Given the account "work" has the mailboxes "Sent"
    And the IMAP server marks "Sent" as its Sent mailbox
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "cc": ["carol@example.test"], "bcc": ["dave@example.test"], "subject": "Lunch at the café", "body": "See you at the café on Friday — Alice"}
    When the user asks Kleia "Tell Bob I'll see him at the café"
    Then the call to "email.send" succeeds
    And the SMTP server received 1 message
    And the mailbox "Sent" of the account "work" received one message, marked as read
    And the saved copy is the sent message plus the header "Bcc: dave@example.test"
    And the IMAP server was asked to create no mailbox
    And the model is told the email was sent, and its copy "saved"
    And the journal records "email.send" with the outcome "success" and no warning
    And the journal entry of "email.send" holds a digest of its arguments, naming none of "bob@example.test", "carol@example.test", "dave@example.test" and "Lunch at the café"

  Scenario: nothing is saved for an account whose server keeps its own copy
    Given the account "work" has the mailboxes "Sent"
    And the IMAP server marks "Sent" as its Sent mailbox
    And the account "work" says its server saves a copy of the emails it sends
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" succeeds
    And the SMTP server received 1 message
    And the IMAP server received no message to store
    And the model is told the email was sent, and its copy "skipped"

  Scenario Outline: the copy goes to the mailbox marked Sent, else to the fallback name
    Given the account "work" has the mailboxes <mailboxes>
    And the IMAP server <special use>
    And the account "work" names its Sent folder "<fallback>"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" succeeds
    And the mailbox "<saved in>" of the account "work" received one message, marked as read
    And the IMAP server received no other message to store
    And the model is told the email was sent, and its copy "saved"

    Examples:
      | mailboxes                | special use                              | fallback | saved in   |
      | "Sent" and "Sent Items"  | marks "Sent Items" as its Sent mailbox   | Sent     | Sent Items |
      | "Sent" and "Sent Items"  | does not support special-use mailboxes   | Sent     | Sent       |
      | "Sent" and "Envoyés"     | does not support special-use mailboxes   | Envoyés  | Envoyés    |

  Scenario: without a Sent mailbox nor the fallback, the copy fails naming the folder, and nothing is created
    Given the account "work" has the mailboxes "Archive"
    And the IMAP server marks "Archive" as its Archive mailbox
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" succeeds
    And the SMTP server received 1 message
    And the model is told the email was sent, and its copy "failed", with a reason naming the folder "Sent"
    And the IMAP server received no message to store
    And the IMAP server was asked to create no mailbox

  Scenario Outline: a copy that fails never makes the email unsent
    Given the account "work" has the mailboxes "Sent"
    And <failure>
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" succeeds
    And the SMTP server received 1 message
    And the model is told the email was sent, and its copy "failed", with a reason
    And the journal records "email.send" with the outcome "success" and the warning "email.sent_copy_failed"

    Examples:
      | failure                                                |
      | the IMAP server refuses to store messages              |
      | the IMAP server of the account "work" is unreachable   |
      | the account "work" names its Sent folder "Sent Mail"   |

  Scenario: an email the SMTP server refused is not copied
    Given the account "work" has the mailboxes "Sent"
    And the SMTP server refuses the recipient "ghost@example.test"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test", "ghost@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob and Ghost I'll see them on Friday"
    Then the call to "email.send" fails because a recipient was refused
    And the IMAP server received no message to store

  Scenario: an email whose outcome is unknown is not copied
    Given the account "work" has the mailboxes "Sent"
    And tool calls time out after 2 seconds
    And the SMTP server never confirms the messages it receives
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Lunch", "body": "See you on Friday."}
    When the user asks Kleia "Tell Bob I'll see him on Friday"
    Then the call to "email.send" fails because its outcome is unknown
    And the IMAP server received no message to store
