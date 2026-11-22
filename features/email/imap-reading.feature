# language: en
@E10-1
Feature: List and read emails over IMAP
  The user lists one mailbox, newest first, or reads one message. Kleia only
  looks: it opens the mailbox read-only and never marks a message as read,
  moves or deletes it. Without a mailbox name, the inbox is listed. Headers,
  text and HTML arrive decoded to UTF-8, whatever the charset of the message;
  attachments are described (name, type, size as announced by the server),
  never downloaded. A part larger than 1 MiB is cut, and the message says so.

  Background:
    Given an implicit TLS IMAP server with a trusted certificate
    And the IMAP account "alice@example.test" whose password is stored under "email/work"

  Scenario: list the inbox newest first
    Given the inbox holds the messages:
      | from                       | subject          | date                 | seen | attachment |
      | Bob <bob@example.test>     | Quarterly report | 2026-11-18T09:00:00Z | yes  | no         |
      | Carol <carol@example.test> | Lunch on Friday  | 2026-11-19T12:30:00Z | no   | no         |
      | Dave <dave@example.test>   | Signed contract  | 2026-11-20T16:45:00Z | no   | yes        |
    When the user lists the inbox with a limit of 2
    Then the list shows, in order:
      | from                       | subject         | date                 | seen | attachment |
      | Dave <dave@example.test>   | Signed contract | 2026-11-20T16:45:00Z | no   | yes        |
      | Carol <carol@example.test> | Lunch on Friday | 2026-11-19T12:30:00Z | no   | no         |

  Scenario: a message is read with its headers, text and HTML decoded to UTF-8
    Given the inbox holds the message "cafe-order.eml"
    And the user found the message "Order for the café" in the inbox
    When the user reads that message
    Then the message is from "Zoé Martin <zoe@example.test>"
    And the message is addressed to "Alice <alice@example.test>" with "Bob <bob@example.test>" in copy
    And the message is dated 2026-11-19T08:30:00Z
    And the message text is "The crème brûlée order is attached."
    And the message HTML is "<p>The crème brûlée order is attached.</p>"
    And the message is not truncated

  Scenario: attachments are described, not downloaded
    Given the inbox holds the message "cafe-order.eml"
    And the user found the message "Order for the café" in the inbox
    When the user reads that message
    Then the message lists the attachments:
      | name      | type            | size |
      | order.pdf | application/pdf | 40   |

  Scenario: reading a message leaves it unread on the server
    Given the inbox holds the messages:
      | from                   | subject          | date                 | seen | attachment |
      | Bob <bob@example.test> | Quarterly report | 2026-11-20T09:00:00Z | no   | no         |
    And the user found the message "Quarterly report" in the inbox
    When the user reads that message
    Then the message "Quarterly report" is still unread on the server

  Scenario: a part larger than the part limit is cut and flagged
    Given the inbox holds the message "Server logs" whose text is 1 KiB longer than the part limit
    And the user found the message "Server logs" in the inbox
    When the user reads that message
    Then the message is truncated
    And the message text is the beginning of the original text, no longer than the part limit
