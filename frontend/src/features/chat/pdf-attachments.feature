# language: en
@E17-10
Feature: PDF documents on their chip and card
  A PDF can be sent to every model: one that reads PDFs natively receives
  the document, any other its extracted text. Its chip and its card show
  its page count. A PDF with no selectable text (a scan) warns on its chip
  when the selected model only reads the text of PDFs, and sending waits
  until it is removed or the model changed. A PDF whose text is over the
  text budget offers the choices of a long text, unless the model reads it
  natively. A refused PDF shows the message of its error code.

  Scenario: the chip of a PDF shows its page count, and it can be sent to a model that reads no PDF
    Given an open conversation whose model reads no PDF
    When I attach "report.pdf", a PDF of 1200 bytes and 12 pages
    Then the chip "report.pdf" shows "1.2 kB · 12 pages" and no warning
    And "Send" is enabled

  Scenario: a PDF without selectable text warns until the model reads PDFs
    Given an open conversation whose model reads no PDF
    When I attach "scan.pdf", a PDF of 1200 bytes and 2 pages, without selectable text
    Then the chip "scan.pdf" warns "This PDF contains no selectable text"
    And "Send" is disabled
    When the conversation switches to a model that reads PDFs
    Then the chip "scan.pdf" has no warning
    And "Send" is enabled

  Scenario: the warning is translated
    Given an open conversation whose model reads no PDF, in "fr"
    When I attach "scan.pdf", a PDF of 1200 bytes and 2 pages, without selectable text
    Then the chip "scan.pdf" warns "Ce PDF ne contient pas de texte sélectionnable"

  Scenario: the text budget does not apply to a PDF the model reads natively
    Given an open conversation whose model reads PDFs
    When I attach "manual.pdf", a PDF of 100 pages whose text is over the budget of 1024 bytes
    Then the chip "manual.pdf" offers no choice
    And "Send" is enabled
    When the conversation switches to a model that reads no PDF
    Then the chip "manual.pdf" offers "Send truncated: manual.pdf"
    And "Send" is disabled

  Scenario: a refused PDF shows the message of its code
    Given an open conversation whose model reads no PDF
    When I attach "secret.pdf", refused with "attachment.encrypted"
    Then the chip "secret.pdf" reads "“secret.pdf” is protected by a password: Kleia doesn’t open it. Remove the password, or attach another copy."

  Scenario: the card of a sent PDF shows its page count
    Given an open conversation whose turn "Read it" holds "report.pdf" of 12 pages
    Then the card "report.pdf" reads "12 pages"
