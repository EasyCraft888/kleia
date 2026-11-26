# language: en
@E38-8
Feature: Documents read by a docling-serve the user hosts
  The document module "docling" reads PDFs, images and Office documents on
  a docling-serve instance the user hosts: the document is posted as a
  multipart form to <address>/v1/convert/file, asking for Markdown with
  OCR, with the optional API key from the keychain in the X-Api-Key
  header. The Markdown docling-serve returns is the text of the document,
  produced by the module "docling".

  The module waits a limited time for the answer (300 seconds unless set)
  and refuses, before anything is sent, a document over its size limit
  (100 MiB unless set). Failures carry the codes of ADR 0057, with the id
  "docling"; nothing is retried. A docling-serve that finds no text lets
  the router try the next module of the type; a document it cannot
  convert is unreadable.

  A document sent to docling-serve leaves the machine, and needs the
  user's consent, unless its address is on the loopback or the user marked
  the endpoint trusted (the warning itself is shown by E38-9).

  The scenarios ask the router for the text of a document. docling-serve
  is a fake server on this machine that replays, one answer per request
  and in order, cassettes hand-written from the documented API shape; the
  answer "silence" is a server that never answers. No network.

  Background:
    Given docling-serve runs on this machine, with its API key "dk-test" in the keychain
    And the docling module waits at most 1 second for an answer

  Scenario: a Word document routed to docling comes back as its Markdown, named docling
    Given the user's routing table sends office documents to "docling"
    And docling-serve answers in order:
      | answer         |
      | success_report |
    When a reader asks for the text of "report.docx" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "docling"
    And docling-serve received 1 request at "/v1/convert/file", with the API key "dk-test"
    And the request carried the bytes of "report.docx" as they are, as a "docx" file, asking for Markdown with OCR

  Scenario Outline: docling-serve answering <answer> gives the code <code>, and nothing is retried
    Given the user's routing table sends pdf documents to "docling" then "ocr"
    And docling-serve answers in order:
      | answer   |
      | <answer> |
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "<code>" and the parameters "<parameters>"
    And docling-serve received 1 request at "/v1/convert/file", with the API key "dk-test"
    And the module "ocr" was not asked

    Examples:
      | answer             | code                           | parameters                               |
      | error_401          | settings.provider_unauthorized | id=docling                               |
      | error_403          | settings.provider_unauthorized | id=docling                               |
      | error_404          | settings.provider_unsupported  | id=docling; capability=document_analysis |
      | error_405          | settings.provider_unsupported  | id=docling; capability=document_analysis |
      | error_413          | document_analysis.too_large    | limit=100; unit=mib                      |
      | error_500          | settings.provider_unreachable  | id=docling                               |
      | error_200_not_json | settings.provider_unreachable  | id=docling                               |
      | silence            | settings.provider_unreachable  | id=docling                               |

  Scenario Outline: a document docling-serve cannot convert (<answer>) is unreadable, and the next module is not tried
    Given the user's routing table sends pdf documents to "docling" then "ocr"
    And docling-serve answers in order:
      | answer   |
      | <answer> |
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails as unreadable
    And docling-serve received 1 request at "/v1/convert/file", with the API key "dk-test"
    And the module "ocr" was not asked

    Examples:
      | answer          |
      | error_400       |
      | error_422       |
      | partial_success |
      | failure         |

  Scenario: a document in which docling-serve finds no text goes to the next module
    Given the user's routing table sends pdf documents to "docling" then "ocr"
    And docling-serve answers in order:
      | answer        |
      | success_empty |
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text is "Text read by ocr.", produced by the module "ocr"
    And docling-serve received 1 request at "/v1/convert/file", with the API key "dk-test"

  Scenario Outline: a docling module that cannot be used is refused with <code> before anything is sent
    Given the user's routing table sends pdf documents to "docling"
    And <situation>
    When a reader asks for the text of a PDF of <size>
    Then the read fails with the code "<code>" and the parameters "<parameters>"
    And nothing reached docling-serve

    Examples:
      | situation                                            | size  | code                             | parameters          |
      | the docling endpoint has no address                  | 1 KiB | document_analysis.not_configured | type=pdf            |
      | the docling endpoint is at "ftp://docling.lan/"      | 1 KiB | settings.invalid_url             |                     |
      | the API key of docling-serve is not in the keychain  | 1 KiB | settings.provider_key_missing    | id=docling          |
      | nothing answers at the address of docling-serve      | 1 KiB | settings.provider_unreachable    | id=docling          |
      | the docling module takes documents of at most 2 MiB  | 3 MiB | document_analysis.too_large      | limit=2; unit=mib   |

  Scenario Outline: a document sent to <url> <leaves> the machine when the endpoint is <trust>
    When Kleia checks where a document sent to "<url>" goes, the endpoint being <trust>
    Then the document <leaves> the machine

    Examples:
      | url                           | trust       | leaves      |
      | http://localhost:5001         | not trusted | stays on    |
      | http://127.0.0.1:5001         | not trusted | stays on    |
      | http://[::1]:5001             | not trusted | stays on    |
      | https://docling.team.example  | not trusted | leaves      |
      | https://docling.team.example  | trusted     | stays on    |
