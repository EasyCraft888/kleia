# language: en
@E38-5
Feature: Documents read by the Kleia toolkit
  The document module "kleia_toolkit" reads a document through the Kleia
  toolkit's gateway (ADR 0065, 0084), over gRPC with no credential: the
  document is uploaded, converted by a job and its text collected (E45-3).
  The gateway hands it to its docling-serve as a multipart form to
  /v1/convert/file, asking for Markdown with OCR, with no API key. The
  toolkit URL is the one of the settings (toolkit.url),
  http://127.0.0.1:8765 when they name none. The toolkit reads PDFs,
  scanned PDFs (docling's OCR), images and Office documents; the text it
  returns is produced by the module "kleia_toolkit".

  On this computer (a loopback address) the toolkit reads the documents
  with no consent. On another host the documents leave the machine: the
  module is remote and reads nothing until the user consented to it
  (documents.consented, asked by the Documents section of the settings),
  unless the endpoint is marked trusted. A remote module the user never
  consented to lets the router try the next module of the type, so nothing
  leaves the computer.

  No fallback: a toolkit that does not answer, or answers wrong, fails
  with settings.provider_unreachable {id: kleia_toolkit}, and the document
  goes to no other module.

  The toolkit is the real gateway on an in-memory gRPC listener at the
  toolkit URL's host and port, its jobs in an in-memory Redis, in front of
  a fake docling-serve on this machine that replays, one answer per
  request and in order, the cassettes of the docling module; the answer
  "silence" is a server that never answers. No network.

  Background:
    Given the Kleia toolkit runs on this machine
    And the toolkit waits at most 1 second for docling-serve's answer

  Scenario Outline: <format> routed to the toolkit on this computer comes back as its Markdown, with no key and no consent
    Given the user's routing table sends <type> documents to "kleia_toolkit"
    And the toolkit answers "success_report"
    When a reader asks for the text of "<file>" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the toolkit's docling-serve received 1 request at "/v1/convert/file", through the gateway at "127.0.0.1:8765", without credential
    And the request to the toolkit carried the bytes of "<file>" as they are, as a "<ext>" file, asking for Markdown with OCR
    And the module "kleia_toolkit" is not remote

    Examples:
      | format             | type   | file        | ext  |
      | a PDF              | pdf    | text.pdf    | pdf  |
      | a scanned PDF      | pdf    | scanned.pdf | pdf  |
      | a Word document    | office | report.docx | docx |
      | an Excel workbook  | office | budget.xlsx | xlsx |
      | a PowerPoint deck  | office | deck.pptx   | pptx |

  Scenario Outline: an image of type <media type> is read by the toolkit as a "<ext>" file
    Given the user's routing table sends image documents to "kleia_toolkit"
    And the toolkit answers "success_report"
    When a reader asks for the text of a document of media type "<media type>"
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the toolkit's docling-serve received 1 request at "/v1/convert/file", through the gateway at "127.0.0.1:8765", without credential
    And the request to the toolkit carried a "<ext>" file, asking for Markdown with OCR

    Examples:
      | media type | ext  |
      | image/png  | png  |
      | image/jpeg | jpg  |
      | image/tiff | tiff |

  Scenario Outline: the toolkit at <url>, <trust>, <consent>, reads a PDF
    Given the toolkit endpoint is at "<url>", <trust>
    And the user's routing table sends pdf documents to "kleia_toolkit" then "ocr"
    And the user <consent> to the module "kleia_toolkit"
    And the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the toolkit's docling-serve received 1 request at "/v1/convert/file", through the gateway at "<host>", without credential
    And the module "ocr" was not asked
    And the module "kleia_toolkit" is <remote>

    Examples:
      | url                              | trust       | consent         | host                      | remote     |
      | http://localhost:9000            | not trusted | did not consent | localhost:9000            | not remote |
      | http://[::1]:9000/               | not trusted | did not consent | [::1]:9000                | not remote |
      | http://toolkit.team.example:8765 | trusted     | did not consent | toolkit.team.example:8765 | not remote |
      | http://toolkit.team.example:8765 | not trusted | consented       | toolkit.team.example:8765 | remote     |

  Scenario: the toolkit on another host, not trusted, reads nothing before the user's consent
    Given the toolkit endpoint is at "http://toolkit.team.example:8765", not trusted
    And the user's routing table sends pdf documents to "kleia_toolkit" then "ocr"
    And the user did not consent to the module "kleia_toolkit"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text is "Text read by ocr.", produced by the module "ocr"
    And nothing reached the toolkit
    And the module "kleia_toolkit" is remote

  Scenario Outline: a toolkit that <fails> gives settings.provider_unreachable named kleia_toolkit, and no other module reads the document
    Given the user's routing table sends pdf documents to "kleia_toolkit" then "ocr"
    And <situation>
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_unreachable" and the parameters "id=kleia_toolkit"
    And the module "ocr" was not asked

    Examples:
      | fails                 | situation                                  |
      | does not run          | nothing answers at the toolkit's address   |
      | never answers         | the toolkit answers "silence"              |
      | fails on the server   | the toolkit answers "error_500"            |
      | answers with no JSON  | the toolkit answers "error_200_not_json"   |

  Scenario: a toolkit refusing the conversion route is unsupported, named kleia_toolkit
    Given the user's routing table sends pdf documents to "kleia_toolkit" then "ocr"
    And the toolkit answers "error_404"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_unsupported" and the parameters "id=kleia_toolkit; capability=document_analysis"
    And the module "ocr" was not asked
