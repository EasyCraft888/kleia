# language: en
@E17-11
Feature: Office documents
  Word, Excel, PowerPoint and OpenDocument files (DOCX, XLSX, PPTX, ODT,
  ODS, ODP) reach every model as their text, as Markdown, extracted by the
  document analysis module the routing table names for Office documents
  (ports.TextExtractor, E38-4; Kleia embeds no reader since E38-18, the
  fidelity of the Markdown is the module's): no office suite is needed,
  and no model receives the file itself. A sheet longer than the row
  limit of the settings (attachments.max_sheet_rows) keeps its header row
  and its first rows: the model reads a marker, the user a notice. The
  whole text then goes through the pipeline of text files (delimiters,
  the text budget, the user's choice over it). Nothing in a document
  runs: the extractor only reads, macro-enabled files are refused. Legacy
  .doc, .xls and .ppt files are refused with a message asking to save
  them in the newer format. The extractor of these scenarios is a fake.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images

  Scenario Outline: a macro-enabled document is refused (<file>)
    Given the user's disk holds the file "<file>" with a macro-enabled <format>
    When the interface registers the path of "<file>"
    Then the registration is refused with the code "attachment.unsupported_type" and the parameters:
      | name      | <file>       |
      | mediaType | <mediaType>  |
    And no attachment is stored

    Examples:
      | file         | format                  | mediaType                                                |
      | letter.docm  | Word document           | application/vnd.ms-word.document.macroEnabled.12         |
      | budget.xlsm  | Excel workbook          | application/vnd.ms-excel.sheet.macroEnabled.12           |
      | deck.pptm    | PowerPoint presentation | application/vnd.ms-powerpoint.presentation.macroEnabled.12 |
      | macros.odt   | OpenDocument text       | application/vnd.oasis.opendocument.text.macroEnabled     |
      | macros.ods   | OpenDocument spreadsheet | application/vnd.oasis.opendocument.spreadsheet.macroEnabled |

  Scenario Outline: a legacy <format> file is refused, asking for the newer format
    Given the user's disk holds the file "<file>" with a legacy <kind>
    When the interface registers the path of "<file>"
    Then the registration is refused with the code "attachment.legacy_office" and the parameters:
      | name   | <file>   |
      | format | <format> |
    And no attachment is stored

    Examples:
      | file        | kind                    | format |
      | letter.doc  | Word document           | doc    |
      | budget.xls  | Excel workbook          | xls    |
      | deck.ppt    | PowerPoint presentation | ppt    |

  Scenario Outline: a document protected by a password is refused (<file>)
    Given the user's disk holds the file "<file>" with <content>
    When the interface registers the path of "<file>"
    Then the registration is refused with the code "attachment.encrypted" and the parameters:
      | name | <file> |
    And no attachment is stored

    Examples:
      | file        | content                                       |
      | secret.docx | a Word document protected by a password       |
      | secret.odt  | an OpenDocument text protected by a password  |

  Scenario: a document the extractor cannot read is refused when attached
    Given the user's disk holds the file "broken.docx" with a damaged Word document
    When the interface registers the path of "broken.docx"
    Then the registration is refused with the code "attachment.office_unreadable" and the parameters:
      | name | broken.docx |
    And no attachment is stored

  Scenario: a sheet over the row limit keeps its header row and its first rows, the model and the user are told
    Given the attachment settings allow 3 rows per sheet
    And the user's disk holds the file "sales.xlsx" with an Excel workbook of 5 rows in its sheet Sales
    When the interface registers the path of "sales.xlsx"
    Then the interface receives "sales.xlsx" with the sheet "Sales" cut to 3 of 5 rows
    When the user sends "Summarise it" with "sales.xlsx"
    Then the model reads "Summarise it", then the block:
      """
      <file name="sales.xlsx">
      ## Sales

      | Item | Qty |
      | --- | --- |
      | Item 1 | 1 |
      | Item 2 | 2 |
      | Item 3 | 3 |

      [sheet "Sales" truncated: 3 of 5 rows]
      </file>
      """
    When Kleia restarts and the interface opens the conversation
    Then the card of "sales.xlsx" tells the sheet "Sales" was cut to 3 of 5 rows

  Scenario: a summarized spreadsheet still tells its cut sheet on its card
    Given a local model is configured
    And the attachment settings allow 100 rows per sheet
    And the attachment settings allow 1 KB of text
    And the user's disk holds the file "sales.xlsx" with an Excel workbook of 200 rows in its sheet Sales
    When the interface registers the path of "sales.xlsx"
    And the local model summarizes the text as "Sales rose every month."
    And the user summarized "sales.xlsx" and sent "Summarise it" with it summarized
    And Kleia restarts and the interface opens the conversation
    Then the card of "sales.xlsx" tells the sheet "Sales" was cut to 100 of 200 rows

  Scenario: a document not over the row limit is not cut
    Given the attachment settings allow 5 rows per sheet
    And the user's disk holds the file "sales.xlsx" with an Excel workbook of 5 rows in its sheet Sales
    When the interface registers the path of "sales.xlsx"
    Then the interface receives "sales.xlsx" with no sheet cut

  Scenario: the extracted text of a document over the text budget waits for the user's choice
    Given the attachment settings allow 1 KB of text
    And the user's disk holds the file "minutes.docx" with a Word document of 200 lines
    When the interface registers the path of "minutes.docx"
    And the user sends "Summarise it" with "minutes.docx"
    Then the send fails with the code "attachment.over_budget" and the parameters:
      | name      | minutes.docx |
      | size      | 5892         |
      | limit     | 1024         |
      | lines     | 200          |
      | keptLines | 35           |
    And nothing reaches the model
    When the user sends "Summarise it" with "minutes.docx" truncated
    Then the model reads "Summarise it", then "minutes.docx" truncated to its first 35 lines with the marker "[… truncated: showing 35 of 200 lines]"
