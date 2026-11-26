# language: en
@E25-2
Feature: PDF and Office documents in indexed folders
  Besides the plain-text files, the indexer indexes the PDF, Word, Excel
  and PowerPoint documents (.pdf, .docx, .xlsx, .pptx) of the chosen
  folders. Kleia ships no reader: a document goes through the document
  analysis router (ADR 0057, 0066), and a remote module of the routing
  table reads it only if the user consented to it (documents.consented,
  the same consent as for attachments); otherwise the next module of the
  route is tried.

  A document is read again only when its bytes changed. The text of a
  paged document is chunked page by page: a passage never spans two pages,
  and a knowledge.search result gives its page. A document that cannot be
  indexed (unreadable, encrypted, over a limit, no module to read it) is
  skipped whole, listed as not indexed with the code of its reason, and the
  pass goes on. Documents have their own limits: one on their bytes,
  checked before anything is read or sent, and one on their extracted text.

  The scenarios run the real index, fsguard and router, with the
  deterministic fake embedder and fake modules of document analysis: a
  module reads the text the scenarios put in each document.

  Background:
    Given indexed documents are limited to 32 MiB, and their extracted text to 4 MiB
    And the document analysis sends PDF and Office documents to the module "reader", on this computer
    And the folder "Work" holds the documents:
      | file         | page | text                                        |
      | report.pdf   | 1    | Annual report of the Nantes team.           |
      | report.pdf   | 2    | Revenue grew by a third in the Lyon office. |
      | minutes.docx |      | Minutes of the kickoff meeting in March.    |
      | budget.xlsx  |      | Servers 1200, licences 300.                 |
      | deck.pptx    |      | Roadmap for the spring release.             |
    And the file "Work/todo.md" holds "Call the accountant."
    And the user chose the source "Work"

  Scenario: a passage of a PDF is found with its page
    When the indexer makes a pass
    Then knowledge.search for "Lyon office revenue" finds "Revenue grew by a third in the Lyon office." in "Work/report.pdf", page 2

  Scenario: PDF and Office documents are indexed beside the text files, other files stay silently out
    Given the file "Work/old.doc" holds "a legacy Word document"
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Work/budget.xlsx  |
      | Work/deck.pptx    |
      | Work/minutes.docx |
      | Work/report.pdf   |
      | Work/todo.md      |
    And the indexer lists no file as not indexed

  Scenario: a document that cannot be read is listed with its reason, the pass goes on
    Given "Work/locked.pdf" is a PDF protected by a password
    And "Work/broken.docx" is a damaged Word document
    When the indexer makes a pass
    Then the indexer lists as not indexed:
      | file             | reason     |
      | Work/broken.docx | unreadable |
      | Work/locked.pdf  | encrypted  |
    And the index holds exactly the files:
      | Work/budget.xlsx  |
      | Work/deck.pptx    |
      | Work/minutes.docx |
      | Work/report.pdf   |
      | Work/todo.md      |

  Scenario: a remote module the user did not consent to receives nothing, the next module of the route reads the document
    Given the document analysis sends PDF documents to the module "cloud_reader", on another computer, then to "reader"
    And the user never consented to the module "cloud_reader"
    When the indexer makes a pass
    Then the module "cloud_reader" received no document
    And the module "reader" read "Work/report.pdf" once

  Scenario: a document no module may read is skipped and reported
    Given the document analysis sends PDF documents only to the module "cloud_reader", on another computer
    And the user never consented to the module "cloud_reader"
    When the indexer makes a pass
    Then the module "cloud_reader" received no document
    And the indexer lists "Work/report.pdf" as not indexed with the code "document_analysis.not_configured" and the type "pdf"
    And the index holds exactly the files:
      | Work/budget.xlsx  |
      | Work/deck.pptx    |
      | Work/minutes.docx |
      | Work/todo.md      |

  Scenario: a document over the size limit is never sent to a module
    Given "Work/scans.pdf" is a PDF of 33 MiB
    When the indexer makes a pass
    Then the module "reader" never read "Work/scans.pdf"
    And the indexer lists "Work/scans.pdf" as not indexed with the code "knowledge.document_too_large"
    And the index holds exactly the files:
      | Work/budget.xlsx  |
      | Work/deck.pptx    |
      | Work/minutes.docx |
      | Work/report.pdf   |
      | Work/todo.md      |

  Scenario: a document whose extracted text is over the limit is skipped whole
    Given "Work/archive.pdf" is a PDF whose text is 5 MiB
    When the indexer makes a pass
    Then the indexer lists "Work/archive.pdf" as not indexed with the code "knowledge.document_too_large"
    And the index holds exactly the files:
      | Work/budget.xlsx  |
      | Work/deck.pptx    |
      | Work/minutes.docx |
      | Work/report.pdf   |
      | Work/todo.md      |

  Scenario: a rescan of an unchanged document does not read it again
    Given the indexer made a pass that indexed "Work/report.pdf"
    When the indexer makes a pass
    Then the module "reader" read "Work/report.pdf" once
    And only 0 chunks were embedded by this pass

  Scenario: a changed document is read and indexed again
    Given the indexer made a pass that indexed "Work/report.pdf"
    And the document "Work/report.pdf" now holds the pages:
      | page | text                                 |
      | 1    | Annual report of the Nantes team.    |
      | 2    | Revenue doubled in the Lyon office.  |
    When the indexer makes a pass
    Then the module "reader" read "Work/report.pdf" twice
    And knowledge.search for "Lyon office revenue" finds "Revenue doubled in the Lyon office." in "Work/report.pdf", page 2

  Scenario: a deleted document is forgotten
    Given the indexer made a pass that indexed "Work/report.pdf"
    And the file "Work/report.pdf" is deleted
    When the indexer makes a pass
    Then a search of the index for "Lyon office" finds nothing from "Work/report.pdf"
