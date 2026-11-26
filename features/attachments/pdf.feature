# language: en
@E17-10
Feature: PDF documents
  A model that reads PDFs natively receives the document itself: a
  document block for Anthropic, a file part for an OpenAI-compatible
  provider whose model declares it. Any other model reads its text,
  extracted by a document analysis module (ports.TextExtractor), page by
  page after a marker naming the page, through the pipeline of text files:
  between delimiters naming the file, under the text budget, the user
  choosing over it. The page count is read when the PDF is attached, and
  the limit of pages per PDF is a setting (attachments.max_pdf_pages), the
  size limit the one of every file. A PDF protected by a password is
  refused; one with no text layer cannot reach a model that only reads
  text (OCR is E13-5). Over what the model reads natively in one request,
  a PDF is read as text, and the user is told.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images

  Scenario: a PDF is attached with its page count
    Given the user's disk holds the file "report.pdf" with a PDF of 3 pages
    When the interface registers the path of "report.pdf"
    Then the interface receives the PDF "report.pdf" of 3 pages

  Scenario: a model that reads PDFs natively receives the document
    Given the model reads PDFs natively
    And the user registered "report.pdf" holding a PDF of 3 pages
    When the user sends "Summarise it" with "report.pdf"
    Then the model reads "Summarise it", then the PDF "report.pdf" as a document

  Scenario Outline: <provider> receives the PDF as <form>
    Given the model is served by the <provider> adapter
    And the user registered "report.pdf" holding a PDF of 3 pages
    When the user sends "Summarise it" with "report.pdf"
    Then the request sent to the provider holds, in order:
      | text   | Summarise it      |
      | text   | [pdf: report.pdf] |
      | <form> | <detail>          |

    Examples:
      | provider          | form           | detail          |
      | Anthropic         | document block | application/pdf |
      | OpenAI-compatible | file part      | report.pdf      |

  Scenario: any other model reads the extracted text, page by page
    Given the user registered "report.pdf" holding a PDF of 3 pages
    When the user sends "Summarise it" with "report.pdf"
    Then the model reads "Summarise it", then the block:
      """
      <file name="report.pdf">
      [page 1 of 3]
      Text of page 1.

      [page 2 of 3]
      Text of page 2.

      [page 3 of 3]
      Text of page 3.
      </file>
      """
    And the message holding "report.pdf" has the user's origin
    And the conversation is never marked as holding external content

  Scenario: a page without a text layer is marked as such
    Given the user registered "mixed.pdf" holding a PDF of 3 pages whose page 2 is scanned
    When the user sends "Summarise it" with "mixed.pdf"
    Then the model reads "Summarise it", then the block:
      """
      <file name="mixed.pdf">
      [page 1 of 3]
      Text of page 1.

      [page 2 of 3 — no selectable text]

      [page 3 of 3]
      Text of page 3.
      </file>
      """

  Scenario: a PDF with no text layer cannot reach a model that only reads text
    Given the user's disk holds the file "scan.pdf" with a scanned PDF of 2 pages
    When the interface registers the path of "scan.pdf"
    Then the interface receives the PDF "scan.pdf" of 2 pages, without selectable text
    When the user sends "Summarise it" with "scan.pdf"
    Then the send fails with the code "attachment.no_text_layer" and the parameters:
      | name | scan.pdf |
    And nothing reaches the model
    And the saved conversation holds no message

  Scenario: a PDF with no text layer reaches a model that reads PDFs natively
    Given the model reads PDFs natively
    And the user registered "scan.pdf" holding a scanned PDF of 2 pages
    When the user sends "Summarise it" with "scan.pdf"
    Then the model reads "Summarise it", then the PDF "scan.pdf" as a document

  Scenario: a PDF protected by a password is refused
    Given the user's disk holds the file "secret.pdf" with a PDF protected by a password
    When the interface registers the path of "secret.pdf"
    Then the registration is refused with the code "attachment.encrypted" and the parameters:
      | name | secret.pdf |
    And no attachment is stored

  Scenario: a PDF over the page limit of the settings is refused
    Given the attachment settings allow 10 pages per PDF
    And the user's disk holds the file "manual.pdf" with a PDF of 12 pages
    When the interface registers the path of "manual.pdf"
    Then the registration is refused with the code "attachment.too_many_pages" and the parameters:
      | name  | manual.pdf |
      | pages | 12         |
      | limit | 10         |
    And no attachment is stored

  Scenario: the extracted text of a PDF over the text budget waits for the user's choice
    Given the attachment settings allow 1 KB of text
    And the user's disk holds the file "manual.pdf" with a PDF of 100 pages
    When the interface registers the path of "manual.pdf"
    Then the interface receives the PDF "manual.pdf" of 100 pages, its text of 3483 bytes over the text budget of 1024 bytes, with 299 lines of which 88 fit
    When the user sends "Summarise it" with "manual.pdf"
    Then the send fails with the code "attachment.over_budget" and the parameters:
      | name      | manual.pdf |
      | size      | 3483       |
      | limit     | 1024       |
      | lines     | 299        |
      | keptLines | 88         |
    And nothing reaches the model
    When the user sends "Summarise it" with "manual.pdf" truncated
    Then the model reads "Summarise it", then "manual.pdf" truncated to its first 88 lines with the marker "[… truncated: showing 88 of 299 lines]"

  Scenario: a PDF over what the model reads natively in one request is read as text, and the user is told
    Given the model reads PDFs natively, at most 5 pages per request
    And the user registered "report.pdf" holding a PDF of 3 pages and "manual.pdf" holding a PDF of 4 pages
    When the user sends "Compare them" with "report.pdf" then "manual.pdf"
    Then "manual.pdf" reaches the model as a document
    And "report.pdf" reaches the model as its extracted text
    And the interface is told with the code "attachment.pdf_as_text" and the parameters:
      | model | claude-sonnet-5-5 |
      | names | report.pdf |

  Scenario: an earlier PDF without text reaches a model that reads no PDF as a placeholder, and the user is told
    Given the model reads PDFs natively
    And the user registered "scan.pdf" holding a scanned PDF of 2 pages
    And the user sent "Read it" with "scan.pdf"
    And the model does not read images
    When the user sends "And now?" with no attachment
    Then the model receives in the earlier message the text "Read it", then "[pdf: scan.pdf — not shown, no text could be extracted and the current model can't read PDFs]"
    And the interface is told with the code "attachment.documents_omitted" and the parameters:
      | model | claude-sonnet-5-5 |
      | names | scan.pdf   |
