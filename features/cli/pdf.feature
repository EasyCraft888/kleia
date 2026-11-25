# language: en
Feature: PDF text and OCR
  With the PDF module enabled, the assistant reads the text of a PDF in the
  allowed folders, a range of its pages, and recognises the text of a scan
  or an image (OCR) on this computer. The text layer is read by poppler's
  pdftotext when it is installed, and by Kleia's embedded extractor
  otherwise. OCR runs tesseract on an image and ocrmypdf on a scanned PDF,
  in the language of the settings. Reading changes nothing and runs on its
  own; writing a searchable copy of a scan asks. A call reads at most 50
  pages, and the text is external content.

  Background:
    Given the program "pdftotext" is installed
    And the program "tesseract" is installed
    And the program "ocrmypdf" is installed

  @E13-5
  Scenario: the assistant reads a range of pages with pdftotext
    Given the allowed folder holds the file "report.pdf"
    When the model calls the document tool "pdf.read" with {"path": "report.pdf", "first_page": 2, "last_page": 3}
    Then the program call succeeds
    And no confirmation was asked for the program
    And "pdftotext" ran with ["-layout", "-enc", "UTF-8", "-f", "2", "-l", "3", "<allowed>/report.pdf", "-"] in the allowed folder
    And the model receives "--- page 2 ---" from the program
    And the model receives "Text of page 3" from the program

  @E13-5
  Scenario: without pdftotext, the embedded extractor reads the PDF
    Given the program "pdftotext" is not installed
    And the allowed folder holds the PDF "text.pdf" of the extractor's tests
    When the model calls the document tool "pdf.read" with {"path": "text.pdf", "last_page": 2}
    Then the program call succeeds
    And the model receives "(embedded)" from the program
    And the model receives "of page 2" from the program

  @E13-5
  Scenario: the text of a PDF is external content
    Given the allowed folder holds the file "report.pdf"
    When the model calls the document tool "pdf.read" with {"path": "report.pdf"}
    Then the program's output is marked untrusted
    And the conversation is tainted by the program

  @E13-5
  Scenario Outline: page ranges and paths are checked
    Given the allowed folder holds the file "report.pdf"
    When the model calls the document tool "pdf.read" with <args>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "pdftotext" never ran

    Examples:
      | args                                                    | code                  |
      | {"path": "report.pdf", "first_page": 1, "last_page": 51} | pdf.too_many_pages    |
      | {"path": "report.pdf", "first_page": 5, "last_page": 2}  | pdf.invalid_pages     |
      | {"path": "<outside>/secret.pdf"}                        | files.outside_folders |
      | {"path": "missing.pdf"}                                 | files.not_found       |

  @E13-5
  Scenario: a PDF locked by a password is said so
    Given the allowed folder holds the file "encrypted.pdf"
    When the model calls the document tool "pdf.read" with {"path": "encrypted.pdf"}
    Then the program call ends with "failed" and the code "attachment.encrypted"

  @E13-5
  Scenario: a scanned PDF is recognised in the language of the settings, without writing anything
    Given the PDF settings are {"ocr_language": "fra"}
    And the allowed folder holds the scan "scan.pdf"
    When the model calls the document tool "pdf.ocr" with {"path": "scan.pdf", "last_page": 2}
    Then the program call succeeds
    And no confirmation was asked for the program
    And the model receives "Scanned page 1 (fra)" from the program
    And the allowed folder holds no file "scan.ocr.pdf"

  @E13-5
  Scenario: an image is recognised by tesseract, in the language the model asks
    Given the allowed folder holds the scan "photo.png"
    When the model calls the document tool "pdf.ocr" with {"path": "photo.png", "language": "deu"}
    Then the model receives "Recognised text of the image (deu)" from the program
    And "tesseract" ran with ["<allowed>/photo.png", "stdout", "-l", "deu"] in the allowed folder

  @E13-5
  Scenario: an OCR language that is not installed is said so
    Given the allowed folder holds the scan "photo.png"
    When the model calls the document tool "pdf.ocr" with {"path": "photo.png", "language": "xyz"}
    Then the program call ends with "failed" and the code "pdf.ocr_language"

  @E13-5
  Scenario: writing a searchable copy of a scan asks, then writes it
    Given the allowed folder holds the scan "scan.pdf"
    When the model calls the document tool "pdf.ocr_save" with {"path": "scan.pdf", "output": "scan.ocr.pdf"}
    Then a confirmation was asked, showing "ocrmypdf <allowed>/scan.pdf <allowed>/scan.ocr.pdf"
    And the confirmation says the call writes
    And the allowed folder holds a file "scan.ocr.pdf"

  @E13-5
  Scenario: the copy never overwrites a file
    Given the allowed folder holds the scan "scan.pdf"
    And the allowed folder holds the file "scan.ocr.pdf"
    When the model calls the document tool "pdf.ocr_save" with {"path": "scan.pdf", "output": "scan.ocr.pdf"}
    Then the program call ends with "invalid_args" and the code "pdf.output_exists"
    And "ocrmypdf" never ran

  @E13-5
  Scenario: OCR without tesseract is a code the interface turns into "install it"
    Given the program "tesseract" is not installed
    And the allowed folder holds the scan "photo.png"
    When the model calls the document tool "pdf.ocr" with {"path": "photo.png"}
    Then the program call ends with "failed" and the code "cli.binary_missing" for the program "tesseract"
