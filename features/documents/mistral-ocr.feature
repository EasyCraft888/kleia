# language: en
@E38-7
Feature: Mistral OCR document module
  The document analysis can read PDFs and images with Mistral OCR, the
  module "mistral_ocr" of the routing table. The user chooses for it a
  provider of the settings, an OpenAI-compatible entry with an address (the
  Mistral API), and a model, "mistral-ocr-latest" when none is chosen. The
  document goes, whole and as it is, to <address>/ocr of that provider with
  the provider's key from the keychain: a PDF as a document, an image as an
  image, both as data URLs, no image asked back. Mistral answers one Markdown
  text per page, which the module returns in order; the text is the pages
  joined by a blank line, named "mistral_ocr". Every successful call is one
  use of the provider's model on the cost screen, at an unknown cost: the
  API counts pages, not tokens, and Kleia has no price per page.

  A document larger than the module's size limit (50 MiB by default) is
  refused before anything is sent, and an answer with more pages than its
  page limit (1000 by default) gives no text: both are
  document_analysis.too_large, with the limit and its unit. Pages that hold
  no text are no text, and keep their page count. A document Mistral cannot
  process is unreadable, so the router tries no other module. Provider
  failures keep the settings codes of the provider (ADR 0057), are logged
  once without the document or the key, and nothing is retried.

  The scenarios drive the router of a routing table that sends documents to
  "mistral_ocr". Mistral is replayed, one answer per request and in order,
  from cassettes hand-written from the documented API shape (to be replaced
  by recordings). The clock reads the reference time 2026-11-26T09:00:00Z.
  No network.

  Background:
    Given Mistral is the OpenAI-compatible provider "mistral" of the settings, whose key "mk-test" is in the keychain

  Scenario: a scanned PDF routed to Mistral OCR comes back as one Markdown text per page, named mistral_ocr
    Given the user chose the provider "mistral" for Mistral OCR, with its default model
    And the user's routing table sends pdf documents to "mistral_ocr"
    And Mistral answers "ocr_pdf_invoice"
    When a reader asks for the text of "scanned.pdf" from the extractor's test documents
    Then the text read by the module "mistral_ocr" has the pages:
      | markdown                                                     |
      | # Invoice INV-2026-114\n\nConsulting, November: 1 200.00 EUR |
      | ## Payment terms\n\nPayable within 30 days.                  |
    And the text is its pages joined by a blank line
    And Mistral received 1 request at "/v1/ocr", authorised with "mk-test", for the model "mistral-ocr-latest"
    And the request carried "scanned.pdf" as a "document_url" of the media type "application/pdf", no image asked back
    And one use of the model "mistral-ocr-latest" of "mistral" was recorded at the reference time, remote, without tokens, at an unknown cost

  Scenario: an image routed to Mistral OCR is sent as an image, to the model the user chose
    Given the user chose the provider "mistral" for Mistral OCR, with the model "mistral-ocr-2505"
    And the user's routing table sends image documents to "mistral_ocr"
    And the user has the image "receipt.png", a PNG of 40 by 30 pixels
    And Mistral answers "ocr_image_receipt"
    When a reader asks for the text of the image "receipt.png"
    Then the text read by the module "mistral_ocr" has the pages:
      | markdown                       |
      | # Receipt\n\nCoffee 3.20 EUR   |
    And Mistral received 1 request at "/v1/ocr", authorised with "mk-test", for the model "mistral-ocr-2505"
    And the request carried "receipt.png" as an "image_url" of the media type "image/png", no image asked back
    And one use of the model "mistral-ocr-2505" of "mistral" was recorded at the reference time, remote, without tokens, at an unknown cost

  Scenario Outline: a Mistral that answers <status> gives the code <code>, logged once, and nothing is retried
    Given the user chose the provider "mistral" for Mistral OCR, with its default model
    And the user's routing table sends pdf documents to "mistral_ocr"
    And the application log is captured
    And Mistral answers "<answer>"
    When a reader asks for the text of "scanned.pdf" from the extractor's test documents
    Then the read fails with the code "<code>" and the parameters "id=mistral"
    And Mistral received 1 request at "/v1/ocr", authorised with "mk-test", for the model "mistral-ocr-latest"
    And Kleia logged one warning of the document analysis by "mistral_ocr" on "mistral" with the code "<code>", holding neither the document nor the key
    And no use of Mistral was recorded

    Examples:
      | status | answer    | code                           |
      | 401    | error_401 | settings.provider_unauthorized |
      | 429    | error_429 | settings.provider_unreachable  |
      | 500    | error_500 | settings.provider_unreachable  |

  Scenario: a document Mistral cannot process is unreadable, and the next module is not tried
    Given the user chose the provider "mistral" for Mistral OCR, with its default model
    And the user's routing table sends pdf documents to "mistral_ocr" then "reader"
    And Mistral answers "error_422_bad_document"
    When a reader asks for the text of "scanned.pdf" from the extractor's test documents
    Then the read fails as unreadable
    And the module "reader" was not asked
    And Mistral received 1 request at "/v1/ocr", authorised with "mk-test", for the model "mistral-ocr-latest"
    And no use of Mistral was recorded

  Scenario: a PDF whose pages Mistral finds empty gives no text, and keeps its page count
    Given the user chose the provider "mistral" for Mistral OCR, with its default model
    And the user's routing table sends pdf documents to "mistral_ocr"
    And Mistral answers "ocr_pdf_blank_pages"
    When a reader asks for the text of "scanned.pdf" from the extractor's test documents
    Then the read gives no text, with 3 pages, by the module "mistral_ocr"

  Scenario Outline: a document over the module's limit of <limit> is too large
    Given the user chose the provider "mistral" for Mistral OCR, with its default model
    And the user's routing table sends pdf documents to "mistral_ocr"
    And Mistral OCR is limited to <limit>
    And Mistral answers "ocr_pdf_invoice"
    When a reader asks for the text of <document>
    Then the read fails with the code "document_analysis.too_large" and the parameters "<parameters>"
    And Mistral received <requests> requests at "/v1/ocr", authorised with "mk-test", for the model "mistral-ocr-latest"

    Examples:
      | limit  | document                                          | parameters          | requests |
      | 1 MiB  | a generated PDF of 2 MiB                          | limit=1; unit=mib   | 0        |
      | 1 page | "scanned.pdf" from the extractor's test documents | limit=1; unit=pages | 1        |

  Scenario Outline: Mistral OCR that cannot be used is refused with <code> before anything is sent
    Given the user chose the provider "mistral" for Mistral OCR, with its default model
    And the user's routing table sends pdf documents to "mistral_ocr"
    And <situation>
    When a reader asks for the text of "scanned.pdf" from the extractor's test documents
    Then the read fails with the code "<code>" and the parameters "<parameters>"
    And nothing was sent to Mistral

    Examples:
      | situation                                                                       | code                             | parameters                               |
      | the user chose no provider for Mistral OCR                                      | document_analysis.not_configured | type=pdf                                 |
      | the user chose the provider "elsewhere" for Mistral OCR, with its default model | settings.unknown_provider        | id=elsewhere                             |
      | the settings entry "mistral" is of the kind "anthropic"                         | settings.provider_unsupported    | id=mistral; capability=document_analysis |
      | the settings entry "mistral" has no address                                     | settings.provider_unsupported    | id=mistral; capability=document_analysis |
      | the key of "mistral" is not in the keychain                                     | settings.provider_key_missing    | id=mistral                               |
