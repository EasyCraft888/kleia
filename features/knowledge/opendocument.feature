# language: en
@E25-8
Feature: OpenDocument files in indexed folders
  The indexer indexes the LibreOffice documents (.odt, .ods, .odp) of the
  chosen folders like their Word, Excel and PowerPoint counterparts: read
  through fsguard, sent to the document analysis router with their
  OpenDocument media type, and routed as Office documents. The limits, the
  fingerprint, the consent and the "Not indexed" list of the PDF and
  Office documents (E25-2) apply to them unchanged.

  The scenarios run the real index, fsguard and router, with the
  deterministic fake embedder and a fake module of document analysis that
  reads the text the scenarios put in each document.

  Background:
    Given indexed documents are limited to 32 MiB, and their extracted text to 4 MiB
    And the document analysis sends PDF and Office documents to the module "reader", on this computer
    And the folder "Work" holds the documents:
      | file         | text                                       |
      | notes.odt    | Notes of the supplier meeting in Rennes.   |
      | sales.ods    | Bikes 40, helmets 120, locks 75.           |
      | pitch.odp    | Pitch for the autumn trade fair in Lille.  |
      | minutes.docx | Minutes of the kickoff meeting in March.   |
    And the user chose the source "Work"

  Scenario: OpenDocument files are indexed beside the Office documents, as Office documents
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Work/minutes.docx |
      | Work/notes.odt    |
      | Work/pitch.odp    |
      | Work/sales.ods    |
    And the indexer lists no file as not indexed
    And the module "reader" read "Work/notes.odt" as "application/vnd.oasis.opendocument.text"
    And the module "reader" read "Work/sales.ods" as "application/vnd.oasis.opendocument.spreadsheet"
    And the module "reader" read "Work/pitch.odp" as "application/vnd.oasis.opendocument.presentation"

  Scenario: an OpenDocument file over the size limit is never sent to a module
    Given "Work/catalogue.odp" is a document of 33 MiB
    When the indexer makes a pass
    Then the module "reader" never read "Work/catalogue.odp"
    And the indexer lists "Work/catalogue.odp" as not indexed with the code "knowledge.document_too_large"
    And the index holds exactly the files:
      | Work/minutes.docx |
      | Work/notes.odt    |
      | Work/pitch.odp    |
      | Work/sales.ods    |

  Scenario: a rescan of an unchanged OpenDocument file does not read it again
    Given the indexer made a pass that indexed "Work/sales.ods"
    When the indexer makes a pass
    Then the module "reader" read "Work/sales.ods" once
    And only 0 chunks were embedded by this pass
