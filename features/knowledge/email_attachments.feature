# language: en
@E24-6
Feature: Attachments in the email index
  The text of the attachments of an indexed mail is searchable (ADR 0068
  § Attachments). Each attachment of a mail the email source keeps is
  fetched, its text read through the document analysis router as for a
  document of an indexed folder (ADR 0066), and indexed as a source of its
  own: its reference is the mail's followed by "#" and its rank in the
  mail, and it carries the mail's account, folders, sender and date, so the
  scope rules and the search treat it as its mail, and it is forgotten with
  it.

  Two settings keys bound what is fetched: knowledge.email_attachments.max_mib
  (10 by default), checked on the size the server announces before any
  download, and knowledge.email_attachments.types (by default every format
  the file index reads). An attachment over the size, of a type left out,
  that no module may read, or whose text cannot be extracted is skipped and
  counted in its account's progress, never silently lost; an extraction
  failure is also listed as not indexed. A remote module of the router
  reads an attachment only under the existing documents consent.

  The scenarios run the real indexer, the real SQLite index, the email
  module's feed and the real IMAP adapter against an in-memory IMAP server
  on loopback that records the parts it is asked for, the real router over
  fake modules of document analysis, and the deterministic fake embedder:
  never the network.

  Background:
    Given the IMAP account "work" of "alice@work.test" holds the mails:
      | folder | from                   | subject       | date                 | body                            |
      | INBOX  | Bob <bob@example.test> | Budget review | 2026-03-10T09:00:00Z | The pelican budget is approved. |
    And the document analysis reads PDF and Office attachments with the module "reader", on this computer
    And the default scope holds the mail of the account "work" with the rules:
      | rule    | dimension | value         |
      | include | folder    | INBOX         |
      | exclude | sender    | @news.example |

  Scenario: the text of a PDF attached to a kept mail is found, under its mail
    Given the INBOX of "work" also holds the mail "Signed contract" from "Bob <bob@example.test>", saying "The contract is attached.", with the attachments:
      | file         | text                                     |
      | contract.pdf | The albatross clause binds both parties. |
    When the indexer indexes the mail and its attachments
    Then a knowledge search for "albatross" finds the attachment 1 of the mail "Signed contract", of the account "work"

  Scenario: an attachment over the size limit and one of a type left out are never downloaded, and are counted skipped
    Given email attachments are limited to 1 MiB and to the types "pdf"
    And the INBOX of "work" also holds the mail "Quarterly scans" from "Bob <bob@example.test>", saying "The scans and the minutes.", with the attachments:
      | file         | text                          | size  |
      | scans.pdf    | A scanned page of the ledger. | 2 MiB |
      | minutes.docx | Minutes of the kickoff.       |       |
    When the indexer indexes the mail and its attachments
    Then the server was never asked for the attachments "scans.pdf" and "minutes.docx" of the mail "Quarterly scans"
    And the progress of the account "work" counts 2 attachments skipped

  Scenario: a mail deleted from the mailbox is forgotten with its attachments
    Given the INBOX of "work" also holds the mail "Signed contract" from "Bob <bob@example.test>", saying "The contract is attached.", with the attachments:
      | file         | text                                     |
      | contract.pdf | The albatross clause binds both parties. |
    And the indexer indexed the mail and the attachment "contract.pdf" of "Signed contract"
    And the mail "Signed contract" was deleted from the INBOX of "work"
    When the indexer indexes the mail and its attachments
    Then the index holds no attachment
    And a knowledge search for "albatross" finds no mail

  Scenario: an attachment whose text cannot be extracted is counted skipped and listed as not indexed, its mail is indexed
    Given the INBOX of "work" also holds the mail "Locked figures" from "Bob <bob@example.test>", saying "The heron figures are attached.", with the PDF "figures.pdf" protected by a password
    When the indexer indexes the mail and its attachments
    Then the progress of the account "work" counts 1 attachment skipped
    And the indexer lists the attachment "figures.pdf" of the mail "Locked figures" as not indexed, as encrypted
    And a knowledge search for "heron" finds the text of the mail "Locked figures"

  Scenario: the attachments of a mail a sender rule leaves out are never read
    Given the INBOX of "work" also holds the mail "Signed contract" from "Bob <bob@example.test>", saying "The contract is attached.", with the attachments:
      | file         | text                                     |
      | contract.pdf | The albatross clause binds both parties. |
    And the INBOX of "work" also holds the mail "Weekly letter" from "Letters <letter@news.example>", saying "The letter of the week.", with the attachments:
      | file         | text                                  |
      | flamingo.pdf | The flamingo offer of the March sale. |
    When the indexer indexes the mail and its attachments
    Then a knowledge search for "albatross" finds the attachment 1 of the mail "Signed contract", of the account "work"
    And the server was never asked for the attachment "flamingo.pdf" of the mail "Weekly letter"
    And a knowledge search for "flamingo" finds no mail

  Scenario: a remote module the user did not consent to receives no attachment, and the attachment is counted skipped
    Given the document analysis reads PDF attachments only with the module "cloud_reader", on another computer, never consented to
    And the INBOX of "work" also holds the mail "Signed contract" from "Bob <bob@example.test>", saying "The contract is attached.", with the attachments:
      | file         | text                                     |
      | contract.pdf | The albatross clause binds both parties. |
    When the indexer indexes the mail and its attachments
    Then the module "cloud_reader" received no attachment
    And the progress of the account "work" counts 1 attachment skipped
