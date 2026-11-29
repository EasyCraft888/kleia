# language: en
@E46-4
Feature: Email attachments are approved one email at a time
  Attaching a local file is the textbook exfiltration path of a prompt
  injection ("send ~/Documents/… to x@y"). email.send is a once-only tool
  (ADR 0005, ADR 0079): each email, attachments included, is approved on
  its own. Its approval offers "once" only, in a clean conversation as in a
  contaminated one; no answer of the user, no dedicated grant "even in
  contaminated conversations" and no permission the model asks for spares
  the next email its approval. A user rule at "auto" for email.send stays
  the user's own decision: this feature does not override it.

  Before the approval, Kleia marks each attachment file that came from the
  Internet with downloaded true in attachmentFiles, as the files tools'
  download detection tells it (a Downloads folder, the quarantine marker,
  Zone.Identifier); the approval view flags it. A file not downloaded
  carries no such mark.

  Background:
    Given the email module is enabled
    And the email account "work" for "alice@work.test" holds the message "Lunch on Friday" from "Bob <bob@example.test>", dated 2026-11-20T10:00:00+01:00, with the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
    And the account "work" sends as "alice.martin@work.test" through an SMTP server over TLS
    And the email sender's clock reads 2026-11-21T08:00:00Z
    And the allowed folder "Documents" holds the file "report.pdf" reading "%PDF-1.4 Q3 report, revenue up 12%"

  Scenario: approving an email with an attachment for the session does not cover the next one
    Given the user approves every email for the session
    And the model calls, one after the other:
      | tool       | arguments                                                                                                                          |
      | email.send | {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}   |
      | email.send | {"account": "work", "to": ["carol@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]} |
    When the user asks Kleia "Send the Q3 report to Bob and Carol, one email each"
    Then 2 approvals were asked for "email.send"
    And every approval for "email.send" offered only the scope "once"
    And the SMTP server received 2 messages

  Scenario: in a contaminated conversation, a dedicated grant for email.send in the user's defaults does not spare the approval
    Given the conversation already holds external content
    And the user's defaults trust "email.send" even in contaminated conversations
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And the approval for "email.send" warns that the conversation holds external content
    And every approval for "email.send" offered only the scope "once"
    And the call to "email.send" succeeds

  Scenario: answering "always, even in contaminated conversations" saves nothing, and the next email asks again
    Given the conversation already holds external content
    And the user answers every email "yes, always, even in contaminated conversations" for their defaults
    And the model calls, one after the other:
      | tool       | arguments                                                                                                                          |
      | email.send | {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}   |
      | email.send | {"account": "work", "to": ["carol@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]} |
    When the user asks Kleia "Send the Q3 report to Bob and Carol, one email each"
    Then 2 approvals were asked for "email.send"
    And every approval for "email.send" offered only the scope "once"
    And no dedicated grant was saved for "email.send"

  Scenario: the model asking to send emails without approval is told email.send is once-only
    Given the model calls "permissions.request" with {"tool": "email.send", "level": "auto", "reason": "I send the reports every morning"}
    When the user asks Kleia "Send Bob the Q3 report without asking me"
    Then the permission request for "email.send" is answered "once_only"
    And no approval was asked

  Scenario: a downloaded file is marked downloaded in the approval, a local one is not
    Given the allowed folder "Documents" holds the downloaded file "Downloads/invoice.pdf" reading "%PDF-1.4 invoice 2026-118"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Files", "body": "See attached.", "attachments": ["report.pdf", "Downloads/invoice.pdf"]}
    When the user asks Kleia "Send Bob the report and the invoice"
    Then the approval for "email.send" marks the attachment file "Downloads/invoice.pdf" as downloaded
    And the approval for "email.send" does not mark the attachment file "report.pdf" as downloaded
