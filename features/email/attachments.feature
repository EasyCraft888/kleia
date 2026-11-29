# language: en
@E46-1
Feature: Sending files as email attachments
  email.send takes, in attachments, the paths of files the user keeps in the
  folders allowed to Kleia's files tools (10 at most); a relative path is
  relative to the first allowed folder. The model gives paths only, never
  the content of a file. Each path is checked like files.read checks it:
  outside the allowed folders, in a protected zone of the application,
  missing or not a regular file, the call is refused before any approval
  with the files tools' code, naming the path as the model wrote it, and
  nothing is sent.

  Before the approval, Kleia resolves every path and puts the files in the
  prepared argument attachmentFiles: the resolved path, the size and the
  SHA-256 of each one. The assistant fills attachmentFiles in: the model
  never sets it. The attachments, once encoded in base64, weigh 20 MiB
  (20971520 bytes) at most in total, a single file included: a call over
  that limit is refused before the approval, with the limit and the encoded
  size.

  The files are read when the email is sent, after the approval: a file
  deleted or changed since the approval (another size, other bytes) refuses
  the send, naming the file, and nothing leaves.

  An email with attachments is a multipart/mixed message: the plain-text
  body, unchanged, then each file in base64, as an attachment with its file
  name (RFC 2231 for a name that is not ASCII) and the type found from its
  content. A reply keeps its threading. The copy saved in the Sent folder is
  the message sent, attachments included, plus its Bcc header.

  Every kind of account sends attachments: SMTP and Gmail here; Outlook,
  Apple Mail and classic Outlook in attachments-apps.feature (E46-2).

  The approval tells the limit the email is checked against, in the detail
  attachmentsLimit: the account's own limit on the attachments' encoded
  size, in bytes, written in decimal (20971520 for most accounts; 2233944
  for Outlook, the largest one file encoded may weigh within Graph's 3 MiB
  sendMail request). The user may remove attachments before approving
  (E46-3): the edited argument attachments loses them, attachmentFiles
  stays as Kleia prepared it, and only the files still named in
  attachments leave. The result told to the
  model and the journal entry list the attachments sent, by file name and
  size in bytes, never their path nor their content.

  Background:
    Given the email module is enabled
    And the email account "work" for "alice@work.test" holds the message "Lunch on Friday" from "Bob <bob@example.test>", dated 2026-11-20T10:00:00+01:00, with the headers:
      | header     | value                  |
      | Message-ID | <lunch-3@example.test> |
    And the account "work" sends as "alice.martin@work.test" through an SMTP server over TLS
    And the email sender's clock reads 2026-11-21T08:00:00Z
    And the allowed folder "Documents" holds the file "report.pdf" reading "%PDF-1.4 Q3 report, revenue up 12%"

  Scenario: an email with one attachment leaves as multipart/mixed, and its copy in Sent holds the file
    Given the account "work" has the mailboxes "Sent"
    And the IMAP server marks "Sent" as its Sent mailbox
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "bcc": ["dave@example.test"], "subject": "Q3 report", "body": "Hello Bob,\nThe report is attached — Alice", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And nothing had reached the SMTP server when the approval was asked
    And the approval for "email.send" holds the attachment file "report.pdf" of "Documents", with its size and SHA-256
    And the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "bob@example.test" and "dave@example.test"
    And the sent message is multipart/mixed, its text in UTF-8 reading:
      """
      Hello Bob,
      The report is attached — Alice
      """
    And the sent message attaches the file "report.pdf" as "application/pdf", in base64, byte for byte
    And the mailbox "Sent" of the account "work" received one message, marked as read
    And the saved copy is the sent message plus the header "Bcc: dave@example.test"

  Scenario: a file name that is not ASCII is written per RFC 2231
    Given the allowed folder "Documents" holds the file "Compte rendu – été.pdf" reading "%PDF-1.4 compte rendu"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Compte rendu", "body": "Ci-joint.", "attachments": ["Compte rendu – été.pdf"]}
    When the user asks Kleia "Send Bob the minutes"
    Then the call to "email.send" succeeds
    And the sent message attaches the file "Compte rendu – été.pdf" as "application/pdf", in base64, byte for byte
    And the sent message names the attachment "Compte rendu – été.pdf" with an RFC 2231 file name

  Scenario Outline: <what> is refused before any approval, and nothing is sent
    Given the application's folders lie inside the allowed folder "Documents"
    And the file "secret.txt" lies outside the allowed folders
    And the allowed folder "Documents" holds the folder "Reports"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Files", "body": "See attached.", "attachments": ["report.pdf", "<path>"]}
    When the user asks Kleia "Send Bob my files"
    Then the call to "email.send" is refused with the code "<code>" and the parameters:
      | param | value  |
      | path  | <path> |
    And no approval was asked
    And the SMTP server received nothing

    Examples:
      | what                               | path                  | code                  |
      | the application's configuration    | Kleia/config.yaml     | files.protected_zone  |
      | a file outside the allowed folders | ../outside/secret.txt | files.outside_folders |
      | a missing file                     | missing.pdf           | files.not_found       |
      | a folder                           | Reports               | files.not_found       |

  Scenario: a file over the size limit is refused before any approval, with the limit and its encoded size
    Given the allowed folder "Documents" holds the file "scan.pdf" of 16 MiB
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Scan", "body": "The scan.", "attachments": ["scan.pdf"]}
    When the user asks Kleia "Send Bob the scan"
    Then the call to "email.send" is refused as invalid with the code "email.attachment_too_large" and the parameters:
      | param | value    |
      | name  | scan.pdf |
      | limit | 20971520 |
    And the refusal gives the encoded size, over the limit
    And no approval was asked
    And the SMTP server received nothing

  Scenario: files each under the limit but over it together are refused before any approval
    Given the allowed folder "Documents" holds the file "scan-1.pdf" of 8 MiB
    And the allowed folder "Documents" holds the file "scan-2.pdf" of 8 MiB
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Scans", "body": "The scans.", "attachments": ["scan-1.pdf", "scan-2.pdf"]}
    When the user asks Kleia "Send Bob the scans"
    Then the call to "email.send" is refused as invalid with the code "email.attachments_too_large" and the parameters:
      | param | value    |
      | limit | 20971520 |
    And the refusal gives the encoded size, over the limit
    And no approval was asked
    And the SMTP server received nothing

  Scenario Outline: a file that <change> after the approval refuses the send, and nothing is sent
    Given the file "report.pdf" <change> while the user approves the email
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And the call to "email.send" is refused as invalid with the code "email.attachment_changed" and the parameters:
      | param | value      |
      | name  | report.pdf |
    And the SMTP server received nothing

    Examples:
      | change                                   |
      | is rewritten with other bytes, same size |
      | grows by one byte                        |
      | is deleted                               |

  Scenario: attachment files written by the model are refused before any approval
    Given the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"], "attachmentFiles": [{"path": "/etc/hosts", "size": 34, "sha256": "0000000000000000000000000000000000000000000000000000000000000000"}]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then the call to "email.send" is refused as invalid, naming the argument "attachmentFiles"
    And no approval was asked
    And the SMTP server received nothing
    And the model was told, in the arguments of "email.send", never to set "attachmentFiles"

  Scenario: a reply with an attachment keeps its threading
    Given the model calls, one after the other:
      | tool       | arguments                                                                                                                                               |
      | email.list | {}                                                                                                                                                      |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Report attached.", "attachments": ["report.pdf"]} |
    When the user asks Kleia "Send Bob the report in reply"
    Then the call to "email.send" succeeds
    And the sent message has the headers:
      | header      | value                  |
      | Subject     | Re: Lunch on Friday    |
      | In-Reply-To | <lunch-3@example.test> |
      | References  | <lunch-3@example.test> |
    And the sent message attaches the file "report.pdf" as "application/pdf", in base64, byte for byte

  Scenario: a Gmail account sends an attachment through Gmail's upload endpoint
    Given Google's sign-in, faked on loopback, knows Kleia's client "kleia-desktop" with the secret "client-secret-1" and the Google account "alice@gmail.test"
    And the Gmail account "perso" of "alice@gmail.test" was signed in from the settings
    And the model calls "email.send" with {"account": "perso", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then an approval was asked for "email.send" only
    And the call to "email.send" succeeds
    And Gmail was given one message to send, through its upload endpoint
    And the message given to Gmail attaches the file "report.pdf" as "application/pdf", in base64, byte for byte
    And the Gmail API was asked to change nothing

  @E46-3
  Scenario: the approval tells the account's limit on attachments
    Given the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then the approval for "email.send" gives the attachments limit 20971520

  @E46-3
  Scenario: the approval of an Outlook email tells Graph's direct-send limit
    Given Microsoft's sign-in, faked on loopback, knows the public client "kleia-entra" and the Microsoft account "alice@contoso.test"
    And the Outlook account "office" of "alice@contoso.test" was signed in from the settings with the client "kleia-entra"
    And the model calls "email.send" with {"account": "office", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf"]}
    When the user asks Kleia "Send Bob the Q3 report"
    Then the approval for "email.send" gives the attachments limit 2233944

  @E46-3
  Scenario: an attachment the user removed is not sent, and the result and the journal list only the one sent
    Given the allowed folder "Documents" holds the file "notes.txt" reading "draft notes, not for Bob"
    And the model calls "email.send" with {"account": "work", "to": ["bob@example.test"], "subject": "Q3 report", "body": "The report.", "attachments": ["report.pdf", "notes.txt"]}
    And the user approves the email after removing the attachment "notes.txt"
    When the user asks Kleia "Send Bob the Q3 report"
    Then the call to "email.send" succeeds
    And the sent message attaches only the files "report.pdf"
    And the model is told the email was sent with the attachments:
      | name       | size |
      | report.pdf | 34   |
    And the journal entry of "email.send" lists the attachments sent:
      | name       | size |
      | report.pdf | 34   |
    And the journal entry of "email.send" holds a digest of its arguments, naming none of "Documents/report.pdf", "notes.txt" and "Q3 report, revenue"

