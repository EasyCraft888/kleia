# language: en
@E46-4
Feature: Attachments of an email in a contaminated conversation
  Attaching a local file is the textbook exfiltration path of a prompt
  injection. When the conversation holds external content (the approval is
  marked contaminated, ADR 0048) and the email.send draft has attachments,
  the attachments block warns that the user should check they meant to send
  these files, in addition to the dialog's usual contamination warning. A
  clean conversation, or a draft without attachments, shows no such
  warning. A file Kleia found to come from the Internet (the files tools'
  download detection: a Downloads folder, the quarantine marker,
  Zone.Identifier) is flagged in its row, contaminated or not. email.send is
  approved one email at a time: its dialog never offers "always", even in a
  contaminated conversation.

  Scenario: in a contaminated conversation, a draft with attachments warns about the files
    Given a pending email draft attaching "report.pdf", in a contaminated conversation
    Then the attachments warn "This conversation contains external content: check that you meant to send these files"
    And a warning says the conversation contains external content that may try to steer the assistant

  Scenario: in a clean conversation, a draft with attachments does not warn about the files
    Given a pending email draft attaching "report.pdf", in a clean conversation
    Then no text asks to check the files to send

  Scenario: in a contaminated conversation, a draft without attachments has no attachment warning
    Given a pending email draft without attachments, in a contaminated conversation
    Then no text asks to check the files to send
    And a warning says the conversation contains external content that may try to steer the assistant

  Scenario: a downloaded file is flagged in its row, the others are not
    Given a pending email draft in a clean conversation, attaching:
      | attachment               | path                               | downloaded |
      | report.pdf               | /Users/alice/Documents/report.pdf  | no         |
      | ../Downloads/invoice.pdf | /Users/alice/Downloads/invoice.pdf | yes        |
    Then the row of "invoice.pdf" is flagged as downloaded
    And the row of "report.pdf" is not flagged as downloaded

  Scenario: the email approval offers "Yes, this time" only, even in a contaminated conversation
    Given a pending email draft attaching "report.pdf", in a contaminated conversation
    Then the only choice reads "Yes, this time"

  Scenario: the attachment warning is translated
    Given a pending email draft attaching "report.pdf", in a contaminated conversation, shown in "fr"
    Then the attachments warn "Cette conversation contient du contenu externe : vérifiez que vous vouliez bien envoyer ces fichiers"
