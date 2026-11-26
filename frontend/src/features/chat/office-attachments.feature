# language: en
@E17-11
Feature: Office documents on their chip and card
  Word, Excel, PowerPoint and OpenDocument files can be sent to every
  model, as their extracted text. A spreadsheet whose sheets are longer
  than the row limit tells, on its chip and on its card, which sheets the
  model reads the first rows of; it can still be sent. A refused document
  (a legacy .doc, .xls or .ppt; one Kleia cannot read) shows the message
  of its error code, in the user's language.

  Scenario: an Office document can be sent to any model
    Given an open conversation whose model reads no PDF
    When I attach "letter.docx", a Word document of 2048 bytes
    Then the chip "letter.docx" shows "2 kB" and no warning
    And "Send" is enabled

  Scenario: a sheet cut to the row limit is told on the chip, without blocking the send
    Given an open conversation whose model reads no PDF
    When I attach "sales.xlsx", a workbook whose sheet "Sales" is cut to 1000 of 5000 rows
    Then the chip "sales.xlsx" reads "Sheet “Sales”: the model reads the first 1,000 of 5,000 rows"
    And the chip "sales.xlsx" has no warning
    And "Send" is enabled

  Scenario: the notice of a cut sheet is translated
    Given an open conversation whose model reads no PDF, in "fr"
    When I attach "sales.xlsx", a workbook whose sheet "Sales" is cut to 1000 of 5000 rows
    Then the chip "sales.xlsx" reads "Feuille « Sales » : le modèle en lit les 1 000 premières lignes sur 5 000"

  Scenario: the card of a sent spreadsheet tells its cut sheets
    Given an open conversation whose turn "Sum it" holds "sales.xlsx" whose sheet "Sales" was cut to 1000 of 5000 rows
    Then the card "sales.xlsx" reads "Sheet “Sales”: the model reads the first 1,000 of 5,000 rows"

  Scenario Outline: a legacy Office file is refused, asking for the newer format (<format>)
    Given an open conversation whose model reads no PDF
    When I attach "<file>", refused as a legacy "<format>" file
    Then the chip "<file>" reads "<message>"

    Examples:
      | file       | format | message                                                                                                      |
      | letter.doc | doc    | “letter.doc” is an old .doc file: Kleia doesn’t read this format. Save it as .docx in its application, then attach it again. |
      | deck.ppt   | ppt    | “deck.ppt” is an old .ppt file: Kleia doesn’t read this format. Save it as .pptx in its application, then attach it again.   |

  Scenario: the refusal of a legacy file is translated
    Given an open conversation whose model reads no PDF, in "fr"
    When I attach "budget.xls", refused as a legacy "xls" file
    Then the chip "budget.xls" reads "« budget.xls » est un ancien fichier .xls : Kleia ne lit pas ce format. Enregistrez-le au format .xlsx dans son application, puis joignez-le à nouveau."

  Scenario: a document Kleia cannot read shows the message of its code
    Given an open conversation whose model reads no PDF
    When I attach "broken.docx", refused with "attachment.office_unreadable"
    Then the chip "broken.docx" reads "Kleia couldn’t extract the text of “broken.docx”: the file may be damaged, too large once uncompressed, or too complex. Save it again in its application, or remove it."

  # E38-9: the type a refusal names is shown under its translated name, the
  # one the Documents section of the settings lists it by.

  @E38-9
  Scenario: a document no module reads is refused naming its type under its translated name
    Given an open conversation whose model reads no PDF
    When I attach "minutes.docx", refused because no module reads its type "office"
    Then the chip "minutes.docx" names the type "Office", never its code "office"
