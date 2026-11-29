# language: en
@E46-3
Feature: Attachments in the email approval
  An email.send draft with attachments lists, under its body, every file it
  will send: the file name, its size and its full path, as Kleia resolved
  it before asking. Each file has a checkbox, checked to send it: unchecking
  removes the file from the email, as an edited argument the model is told
  about (ADR 0023); checking it again puts it back. The view never lets the
  user add a file or change a path. The files kept are counted and totalled
  in the sizes of the files themselves. When their total, once encoded in
  base64, goes over 80 % of the limit the account checks
  (the approval detail attachmentsLimit), the view warns that the email may
  be refused; it says nothing without that detail.

  Scenario: the email approval lists each attachment by name, size and full path
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", attaching:
      | attachment    | path                                 | size    |
      | Q3/report.pdf | /Users/alice/Documents/Q3/report.pdf | 1572864 |
      | notes.txt     | /Users/alice/Documents/notes.txt     | 524288  |
    Then the attachments are listed, each checked to be sent:
      | name       | size   | path                                 |
      | report.pdf | 1.5 MB | /Users/alice/Documents/Q3/report.pdf |
      | notes.txt  | 512 kB | /Users/alice/Documents/notes.txt     |
    And the attachments total reads "2 files · 2 MB"
    And the attachments offer no way to add a file or change a path

  Scenario: an unchecked attachment is removed from the approved email
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", attaching:
      | attachment    | path                                 | size    |
      | Q3/report.pdf | /Users/alice/Documents/Q3/report.pdf | 1572864 |
      | notes.txt     | /Users/alice/Documents/notes.txt     | 524288  |
    When I uncheck the attachment "notes.txt" and click "Approve and send"
    Then the validation is answered "approved" with the attachments "Q3/report.pdf" and the attachment files as proposed
    And the attachments total reads "1 file · 1.5 MB"

  Scenario: checking an attachment again puts it back
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", attaching:
      | attachment    | path                                 | size    |
      | Q3/report.pdf | /Users/alice/Documents/Q3/report.pdf | 1572864 |
      | notes.txt     | /Users/alice/Documents/notes.txt     | 524288  |
    When I uncheck the attachment "notes.txt", check it again and click "Approve and send"
    Then the validation is answered "approved" with no edited arguments

  Scenario: every attachment may be removed
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", attaching:
      | attachment    | path                                 | size    |
      | Q3/report.pdf | /Users/alice/Documents/Q3/report.pdf | 1572864 |
      | notes.txt     | /Users/alice/Documents/notes.txt     | 524288  |
    When I uncheck the attachments "report.pdf" and "notes.txt" and click "Approve and send"
    Then the validation is answered "approved" with no attachment left and the attachment files as proposed
    And no attachments total is shown

  Scenario Outline: the view warns only near the account's size limit
    13 MiB encode to more than 80 % of 20 MiB, 12 MiB to exactly 80 %: no
    warning at 80 % itself, nor without the account's limit.

    Given a pending email draft attaching "scan.pdf" of <size> bytes, the account's attachments limit being <limit>
    Then the attachments warning reads <warning>

    Examples:
      | size     | limit    | warning                                                                            |
      | 13631488 | 20971520 | Close to this account's size limit (15 MB): remove a file if the email is refused. |
      | 12582912 | 20971520 | nothing                                                                            |
      | 13631488 | unknown  | nothing                                                                            |

  Scenario: a draft without attachments is unchanged
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", without attachments
    When I click "Approve and send"
    Then the validation is answered "approved" with no edited arguments
    And the draft shows no attachments
