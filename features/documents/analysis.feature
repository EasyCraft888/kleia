# language: en
@E38-4
Feature: Document analysis
  Every reader of documents (the attachments, files.read, the indexer)
  asks one text extractor for the text of a document. That extractor is a
  gate over a single module, the Kleia toolkit (ADR 0086): it finds the
  document's type from its media type (pdf, image, office for Word, Excel
  and PowerPoint, other for anything else) and hands the document to the
  module once the user chose it to read documents, when the module reads
  that type. The text returned names the module that produced it. There is
  no table to fill and no second module to fall back on.

  Kleia embeds no reader (E38-18): until the user chooses the module it is
  never asked and every type is document_analysis.not_configured, with the
  type. So is every type while the module sends the documents to another
  computer and the user never consented to it, a type the module does not
  read, and any type while the module is not configured. A document the module finds encrypted,
  unreadable or too large is returned as is; one it finds no text in comes
  back with no text. The module of these scenarios is a fake, it does not
  reach the network.

  Scenario Outline: a document of type <type> is read by the module the user chose, and the text says which module read it
    Given the user chose the module "reader" to read documents
    When a reader asks for the text of a document of media type "<mediaType>"
    Then the text is "Text read by reader.", produced by the module "reader"

    Examples:
      | type   | mediaType                                                                 |
      | pdf    | application/pdf                                                           |
      | image  | image/png                                                                 |
      | office | application/vnd.openxmlformats-officedocument.wordprocessingml.document   |
      | office | application/vnd.openxmlformats-officedocument.spreadsheetml.sheet         |
      | office | application/vnd.openxmlformats-officedocument.presentationml.presentation |
      | other  | text/plain                                                                |

  @E38-18 @E47-10
  Scenario Outline: a <type> document is not read while the user chose no module, and the module is not asked
    Given the user chose no module to read documents, the module "kleia_toolkit" being registered
    When a reader asks for the text of a document of media type "<mediaType>"
    Then the read fails with the code "document_analysis.not_configured" and the parameters:
      | type | <type> |
    And the module "kleia_toolkit" was not asked

    Examples:
      | type   | mediaType                                                               |
      | pdf    | application/pdf                                                         |
      | image  | image/png                                                               |
      | office | application/vnd.openxmlformats-officedocument.wordprocessingml.document |
      | other  | text/plain                                                              |

  @E47-10
  Scenario: a module that sends the documents to another computer reads nothing before the user's consent
    Given the user chose the module "reader" to read documents
    And the module "reader" sends the documents to another computer, and the user never consented to it
    When a reader asks for the text of a document of media type "application/pdf"
    Then the read fails with the code "document_analysis.not_configured" and the parameters:
      | type | pdf |
    And the module "reader" was not asked

  @E47-10
  Scenario: a module that sends the documents to another computer reads them once the user consented
    Given the user chose the module "reader" to read documents
    And the module "reader" sends the documents to another computer, and the user consented to it
    When a reader asks for the text of a document of media type "application/pdf"
    Then the text is "Text read by reader.", produced by the module "reader"

  @E47-10
  Scenario Outline: a document is not configured when the module <reason>
    Given the user chose the module "reader" to read documents
    And the module "reader" <reason>
    When a reader asks for the text of a document of media type "application/pdf"
    Then the read fails with the code "document_analysis.not_configured" and the parameters:
      | type | pdf |

    Examples:
      | reason                    |
      | does not support the type |
      | is not configured         |

  @E47-10
  Scenario: a document the module finds no text in comes back with no text
    Given the user chose the module "reader" to read documents
    And the module "reader" finds no text
    When a reader asks for the text of a document of media type "application/pdf"
    Then the read finds no text, by the module "reader"

  Scenario Outline: a document the module finds <failure> is returned as is
    Given the user chose the module "reader" to read documents
    And the module "reader" finds the document <failure>
    When a reader asks for the text of a document of media type "application/pdf"
    Then the read fails as <outcome>

    Examples:
      | failure    | outcome    |
      | encrypted  | encrypted  |
      | unreadable | unreadable |
      | too large  | unreadable |

  Scenario: an Office document attached while the module does not read its type is refused, naming the type
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a module that does not read office documents
    And the user's disk holds the file "minutes.docx" with a Word document of 3 lines
    When the interface registers the path of "minutes.docx"
    Then the registration is refused with the code "document_analysis.not_configured" and the parameters:
      | type | office |
    And no attachment is stored

  Scenario: a scanned PDF the module finds no text in still cannot reach a model that only reads text
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a module that finds no text in pdf documents
    And the user's disk holds the file "scanned.pdf" with a PDF of 2 pages
    And the interface registers the path of "scanned.pdf"
    When the user sends "Summarise it" with "scanned.pdf"
    Then the send fails with the code "attachment.no_text_layer" and the parameters:
      | name | scanned.pdf |
    And nothing reaches the model

  # E38-9: a PDF the module does not read is still kept, for a model that
  # reads PDFs natively; its chip warns that its text could not be read, as
  # for a scan.

  @E38-9
  Scenario: a PDF attached while the module does not read its type is kept, flagged as having no readable text
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a module that does not read pdf documents
    And the user's disk holds the file "report.pdf" with a PDF of 2 pages
    When the interface registers the path of "report.pdf"
    Then the interface receives "report.pdf" as a PDF without selectable text

  @E38-18 @E47-10
  Scenario: a PDF attached while the user chose no module reaches no model that only reads text, its type not configured
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a module the user did not choose
    And the user's disk holds the file "report.pdf" with a PDF of 2 pages
    When the interface registers the path of "report.pdf"
    Then the interface receives "report.pdf" as a PDF without selectable text
    When the user sends "Summarise it" with "report.pdf"
    Then the send fails with the code "document_analysis.not_configured" and the parameters:
      | type | pdf |
    And nothing reaches the model

  @E38-18 @E47-10
  Scenario: an Office document attached while the user chose no module is refused, its type not configured
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through a module the user did not choose
    And the user's disk holds the file "minutes.docx" with a Word document of 3 lines
    When the interface registers the path of "minutes.docx"
    Then the registration is refused with the code "document_analysis.not_configured" and the parameters:
      | type | office |
    And no attachment is stored
