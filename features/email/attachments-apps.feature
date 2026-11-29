# language: en
@E46-2
Feature: Sending attachments from Outlook, Apple Mail and classic Outlook accounts
  Every kind of account sends the attachments of email.send, checked,
  limited and read as for SMTP and Gmail (attachments.feature): no kind
  refuses them any more.

  An Outlook account gives Graph the whole message, attachments included,
  in one sendMail request, as MIME in base64. That request carries the
  message only up to Graph's direct-send limit: Kleia caps the base64 MIME
  body at 3 MiB (3145728 bytes), and an email whose attachments would go
  over it is refused before the approval, with the account, the limit and
  the estimated size, and nothing is sent. Kleia never makes an Outlook
  draft, never opens an upload session, and asks Graph to change nothing.

  Apple Mail and classic Outlook attach files themselves, from a path. Kleia
  never gives them the user's own file: once the user approved the email, it
  copies the bytes it checked into a send folder of its own, in the
  application's outgoing folder (a protected zone), readable by the user
  only, each file under its own name, and gives the app the absolute paths
  of those copies. Classic Outlook copies the files into the message while
  the script runs: the send folder is deleted as soon as the script
  returns. Apple Mail may read them later: the send folder is deleted at
  once only when the script failed before sending; otherwise the send folders
  older than one hour are swept before each send with attachments, by the
  email sender's clock.

  Microsoft is faked on loopback; the mail apps are faked behind the
  automation bridge, which reads the files it is given when the script runs.

  Background:
    Given the email module is enabled
    And the email sender's clock reads 2026-11-21T08:00:00Z
    And the allowed folder "Documents" holds the file "report.pdf" reading "%PDF-1.4 Q3 report, revenue up 12%"

  Scenario: an Outlook account sends a small attachment in a single sendMail request, as MIME
    Given Microsoft's sign-in, faked on loopback, knows the public client "kleia-entra" and the Microsoft account "alice@contoso.test"
    And the Outlook account "office" of "alice@contoso.test" was signed in from the settings with the client "kleia-entra"
    And the model calls "email.send" with {"account": "office", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And the call to "email.send" succeeds
    And Microsoft Graph was given one MIME message to send
    And the MIME message given to Microsoft Graph attaches the file "report.pdf" as "application/pdf", in base64, byte for byte
    And Microsoft Graph was asked to change nothing

  Scenario: an Outlook email over Graph's direct-send limit is refused before any approval, and nothing is sent
    Given the allowed folder "Documents" holds the file "scan.pdf" of 3 MiB
    And Microsoft's sign-in, faked on loopback, knows the public client "kleia-entra" and the Microsoft account "alice@contoso.test"
    And the Outlook account "office" of "alice@contoso.test" was signed in from the settings with the client "kleia-entra"
    And the model calls "email.send" with {"account": "office", "to": ["bob@example.test"], "subject": "Scan", "body": "The scan.", "attachments": ["scan.pdf"]}
    When the user asks Kleia "Send Bob the scan"
    Then the call to "email.send" is refused as invalid with the code "email.attachments_too_large_for_account" and the parameters:
      | param   | value   |
      | account | office  |
      | limit   | 3145728 |
    And the refusal gives the encoded size, over the limit
    And no approval was asked
    And Microsoft Graph was given nothing to send

  Scenario: Apple Mail attaches a private copy of the approved file, left for Mail to read
    Given Apple Mail is installed on this Mac and holds the accounts:
      | name   | id                                   | address           |
      | iCloud | 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10 | alice@icloud.test |
    And the Apple Mail account "mac" was added from the settings for the Mail account of "alice@icloud.test"
    And the model calls "email.send" with {"account": "mac", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And the call to "email.send" succeeds
    And Apple Mail sent one new message from the Mail account "iCloud" to "bob@example.test", about "Q3 report", reading "The report."
    And Apple Mail was given one attachment: a copy of "report.pdf" under that name, in a send folder of the application's outgoing folder, holding the file's bytes
    And the copy given to Apple Mail was readable by the user only
    And the copy given to Apple Mail is still there for Mail to read

  Scenario: an Apple Mail reply refused before it was sent deletes its send folder at once
    Given Apple Mail is installed on this Mac and holds the accounts:
      | name   | id                                   | address           |
      | iCloud | 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10 | alice@icloud.test |
    And the Apple Mail account "mac" was added from the settings for the Mail account of "alice@icloud.test"
    And the Apple Mail inbox of "alice@icloud.test" holds the message "Lunch on Friday"
    And the Apple Mail message "Lunch on Friday" carries the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
    And the message "Lunch on Friday" is deleted from Apple Mail while the user approves the reply
    And the model calls, one after the other:
      | tool       | arguments                                                                                                                                                |
      | email.list | {}                                                                                                                                                       |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Report attached.", "attachments": ["report.pdf"]} |
    When the user asks Kleia "Send Bob the report in reply"
    Then the call to "email.send" fails because the email was refused, and nothing was sent
    And Apple Mail sent nothing
    And Apple Mail was given one attachment: a copy of "report.pdf" under that name, in a send folder of the application's outgoing folder, holding the file's bytes
    And the application's outgoing folder holds no send folder

  Scenario: a send with attachments from Apple Mail sweeps the send folders older than one hour
    Given Apple Mail is installed on this Mac and holds the accounts:
      | name   | id                                   | address           |
      | iCloud | 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10 | alice@icloud.test |
    And the Apple Mail account "mac" was added from the settings for the Mail account of "alice@icloud.test"
    And the application's outgoing folder holds the send folder "send-1001", last changed 2026-11-21T06:30:00Z
    And the application's outgoing folder holds the send folder "send-1002", last changed 2026-11-21T07:40:00Z
    And the model calls "email.send" with {"account": "mac", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then the call to "email.send" succeeds
    And the send folder "send-1001" is gone from the application's outgoing folder
    And the send folder "send-1002" is still in the application's outgoing folder
    And the copy given to Apple Mail is still there for Mail to read

  Scenario: classic Outlook attaches a private copy of the approved file, deleted once the script returns
    Given classic Outlook is installed on this Windows computer and holds the accounts:
      | name | store id                                 | address         |
      | Work | 0000000038A1BB1005E5101AA1BB08002B2A56C2 | alice@corp.test |
    And the classic Outlook account "pc" was added from the settings for the Outlook account of "alice@corp.test"
    And the model calls "email.send" with {"account": "pc", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And the call to "email.send" succeeds
    And classic Outlook sent one new message from the Outlook account "Work" to "bob@example.test", about "Q3 report", reading "The report."
    And classic Outlook was given one attachment: a copy of "report.pdf" under that name, in a send folder of the application's outgoing folder, holding the file's bytes
    And the copy given to classic Outlook was readable by the user only
    And the application's outgoing folder holds no send folder
