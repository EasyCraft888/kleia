# language: en
@E38-4
Feature: Document analysis router
  Every reader of documents (the attachments today, the indexer later)
  asks one text extractor for the text of a document. That extractor is a
  router: it finds the document's type from its media type (pdf, image,
  office for Word, Excel and PowerPoint, other for anything else), then
  walks, in order, the modules the routing table lists for that type, and
  returns the first text produced, naming the module that produced it.
  The next module is tried only when a module does not support the type,
  is not configured, or finds no text, so that pdf → [reader, OCR] covers
  scanned PDFs; a document a module finds encrypted, unreadable or too
  large is returned as is. A type with no module is
  document_analysis.not_configured, with the type. Until the embedded
  reader is removed (E38-18), it is the module "embedded" and the default
  table sends PDF and Office documents to it, so attachments read as they
  do today. The modules of these scenarios are fakes, none reaches the
  network.

  Scenario Outline: a document of type <type> goes to the first module of its type and the text says which module read it
    Given the user's routing table sends <type> documents to "first" then "second"
    When a reader asks for the text of a document of media type "<mediaType>"
    Then the text is "Text read by first.", produced by the module "first"
    And the module "second" was not asked

    Examples:
      | type   | mediaType                                                                 |
      | pdf    | application/pdf                                                           |
      | image  | image/png                                                                 |
      | office | application/vnd.openxmlformats-officedocument.wordprocessingml.document   |
      | office | application/vnd.openxmlformats-officedocument.spreadsheetml.sheet         |
      | office | application/vnd.openxmlformats-officedocument.presentationml.presentation |
      | other  | text/plain                                                                |

  Scenario Outline: the next module is tried when the first one <reason>
    Given the user's routing table sends pdf documents to "reader" then "ocr"
    And the module "reader" <reason>
    When a reader asks for the text of a document of media type "application/pdf"
    Then the text is "Text read by ocr.", produced by the module "ocr"

    Examples:
      | reason                    |
      | does not support the type |
      | is not configured         |
      | finds no text             |

  Scenario Outline: a document the first module finds <failure> is returned as is, the next module untried
    Given the user's routing table sends pdf documents to "reader" then "ocr"
    And the module "reader" finds the document <failure>
    When a reader asks for the text of a document of media type "application/pdf"
    Then the read fails as <outcome>
    And the module "ocr" was not asked

    Examples:
      | failure    | outcome    |
      | encrypted  | encrypted  |
      | unreadable | unreadable |
      | too large  | unreadable |

  Scenario: a type with no module is not configured
    Given the user's routing table sends pdf documents to "reader"
    When a reader asks for the text of a document of media type "image/png"
    Then the read fails with the code "document_analysis.not_configured" and the parameters:
      | type | image |
    And the module "reader" was not asked

  Scenario Outline: the default table reads a <format> with the embedded module
    Given Kleia uses its default routing table
    When a reader asks for the text of "<file>" from the extractor's test documents
    Then the text holds "<start>", produced by the module "embedded"

    Examples:
      | format         | file        | start              |
      | PDF            | text.pdf    | of page 1          |
      | Word document  | report.docx | # Quarterly report |
      | Excel workbook | budget.xlsx | ## Budget          |

  Scenario: an Office document attached with no module for its type is refused, naming the type
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a routing table with no module for office documents
    And the user's disk holds the file "minutes.docx" with a Word document of 3 lines
    When the interface registers the path of "minutes.docx"
    Then the registration is refused with the code "document_analysis.not_configured" and the parameters:
      | type | office |
    And no attachment is stored

  Scenario: a scanned PDF attached under the default table still cannot reach a model that only reads text
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through its default routing table
    And the user registered "scanned.pdf" from the extractor's test documents
    When the user sends "Summarise it" with "scanned.pdf"
    Then the send fails with the code "attachment.no_text_layer" and the parameters:
      | name | scanned.pdf |
    And nothing reaches the model

  # E38-9: a PDF no module reads is still kept, for a model that reads PDFs
  # natively; its chip warns that its text could not be read, as for a scan.

  @E38-9
  Scenario: a PDF attached with no module for its type is kept, flagged as having no readable text
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a routing table with no module for pdf documents
    And the user's disk holds the file "report.pdf" with a PDF of 2 pages
    When the interface registers the path of "report.pdf"
    Then the interface receives "report.pdf" as a PDF without selectable text
