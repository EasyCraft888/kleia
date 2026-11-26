# language: en
@E25-9
Feature: EPUB books in indexed folders
  Besides the plain-text files and the PDF and Office documents, the indexer
  indexes the EPUB books (.epub) of the chosen folders. Kleia ships no
  reader: a book goes through the document analysis router as the type
  "ebook", and the Kleia toolkit converts it with pandoc-server (ADR 0067).
  A book is chunked chapter by chapter: a passage never spans two chapters,
  and a knowledge.search result gives its chapter, as a PDF's gives its
  page.

  The limits, the fingerprint, the consent and the "Not indexed" list of
  the documents (ADR 0066) apply unchanged. A book protected by DRM is
  found by Kleia in the book's zip directory, before anything is sent:
  it is listed as not indexed, encrypted.

  The scenarios run the real index, fsguard, router and toolkit module,
  with the deterministic fake embedder and a fake pandoc-server behind the
  toolkit's address: it converts the chapters of the scenarios' books.

  Background:
    Given indexed documents are limited to 32 MiB, and their extracted text to 4 MiB
    And the document analysis sends e-books to the Kleia toolkit, on this computer
    And the book "Books/voyage.epub" holds the chapters:
      | chapter         | text                                              |
      | Departure       | The ship left Nantes at dawn.                     |
      | Arrival in Lyon | The travellers reached the Lyon office by night.  |
    And the user chose the source "Books"

  Scenario: a passage of a book is found with its chapter
    When the indexer makes a pass
    Then knowledge.search for "travellers Lyon office" finds "The travellers reached the Lyon office by night." in "Books/voyage.epub", chapter "Arrival in Lyon"
    And the toolkit converted "Books/voyage.epub" once, from EPUB

  Scenario: a book protected by DRM is reported and never sent
    Given the book "Books/locked.epub" is protected by DRM
    When the indexer makes a pass
    Then the toolkit never received "Books/locked.epub"
    And the indexer lists "Books/locked.epub" as not indexed with the code "knowledge.document_encrypted"
    And the index holds exactly the files:
      | Books/voyage.epub |

  Scenario: a book over the size limit is never sent to the toolkit
    Given the book "Books/atlas.epub" weighs 33 MiB
    When the indexer makes a pass
    Then the toolkit never received "Books/atlas.epub"
    And the indexer lists "Books/atlas.epub" as not indexed with the code "knowledge.document_too_large"
    And the index holds exactly the files:
      | Books/voyage.epub |

  Scenario: a toolkit on another computer the user did not consent to receives no book
    Given the Kleia toolkit runs on another computer
    And the user never consented to the module "kleia_toolkit"
    When the indexer makes a pass
    Then the toolkit received no document
    And the indexer lists "Books/voyage.epub" as not indexed with the code "document_analysis.not_configured" and the type "ebook"

  Scenario: a rescan of an unchanged book does not convert it again
    Given the indexer made a pass that indexed "Books/voyage.epub"
    When the indexer makes a pass
    Then the toolkit converted "Books/voyage.epub" once, from EPUB
    And only 0 chunks were embedded by this pass
