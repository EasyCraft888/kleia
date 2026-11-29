# language: en
@E45-3
Feature: Documents read through the toolkit gateway's uploads and jobs
  The module "kleia_toolkit" reads a document through the Kleia toolkit's
  gateway (ADR 0084) with no call lasting long: it uploads the document in
  resumable chunks (Uploads.Begin, Append, Status), submits a conversion
  job under an id of its own (Documents.Submit), watches it (Jobs.Watch)
  until its result, then acknowledges it (Jobs.Ack). The gateway queues
  the job on its upstream, pandoc-server for an EPUB book and docling-serve
  for any other document, deletes the upload as soon as the upstream
  answered, and keeps the result until Kleia acknowledges it. A job the
  gateway lost when it restarted is submitted again. A full queue or a
  spent upload budget is settings.provider_busy, at once.

  A book protected by DRM is refused on this computer: nothing is
  uploaded. Kleia asks the gateway its API revision first, on each
  connection (Toolkit.Info, E45-6): an outdated toolkit gets no upload. Uploads and jobs belong to the identity that made them: any
  other gets NotFound.

  The gateway is the real one on an in-memory gRPC listener, its jobs in
  an in-memory Redis (miniredis) and its uploads in a temporary folder,
  kept across a restart. Its docling-serve replays, one answer per request
  and in order, the cassettes of the docling module ("silence" never
  answers); its pandoc-server converts the scenarios' books. Kleia's client
  retries within milliseconds. No network.

  Background:
    Given the Kleia toolkit runs on this machine
    And the user's routing table sends pdf documents to "kleia_toolkit"
    And the user's routing table sends ebook documents to "kleia_toolkit"

  Scenario: a document is converted through an upload and a job
    Given the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the gateway received "Uploads/Begin", "Uploads/Append", "Documents/Submit", "Jobs/Watch" and "Jobs/Ack", in that order, without credential
    And the request to the toolkit carried the bytes of "text.pdf" as they are, as a "pdf" file, asking for Markdown with OCR

  Scenario: an EPUB book is converted by pandoc-server
    When a reader asks for the text of the book "voyage.epub" whose chapter "Departure" reads "The ship left Nantes at dawn."
    Then the text has the chapter "Departure" reading "The ship left Nantes at dawn.", produced by the module "kleia_toolkit"
    And pandoc-server converted "voyage.epub" once, from EPUB
    And the toolkit's docling-serve received 0 requests

  Scenario: a book protected by DRM is never uploaded
    When a reader asks for the text of the book "locked.epub", protected by DRM
    Then the read fails as encrypted
    And the gateway received no call

  Scenario: an interrupted upload resumes from the confirmed offset
    Given Kleia uploads to the toolkit in chunks of 1 KiB
    And the answer to the gateway's 2nd "Uploads/Append" is lost
    And the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the gateway received "Uploads/Status" once, and each chunk once, in order
    And the request to the toolkit carried the bytes of "text.pdf" as they are, as a "pdf" file, asking for Markdown with OCR

  Scenario: a job submitted twice runs once
    Given the toolkit answers "success_report"
    And "text.pdf" is uploaded to the gateway
    When its job is submitted twice, then watched to its end
    Then the job succeeded
    And the toolkit's docling-serve received 1 request

  Scenario: a job the gateway lost when it restarted is submitted again and succeeds
    Given the toolkit answers "silence"
    And the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" while the gateway restarts during its conversion
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the gateway received "Documents/Submit" 2 times
    And the toolkit's docling-serve received 2 requests

  Scenario: a full queue gives settings.provider_busy at once
    Given the gateway's docling-serve queue holds 1 job
    And the toolkit answers "silence"
    And the toolkit answers "silence"
    And two readers wait for the text of "text.pdf", the first being converted and the second queued
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_busy" and the parameters "id=kleia_toolkit"
    And the toolkit's docling-serve received 1 request

  Scenario: a spent upload budget gives settings.provider_busy at once
    Given the gateway's upload budget is 1 KiB
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_busy" and the parameters "id=kleia_toolkit"
    And the gateway received "Uploads/Begin", in that order, without credential
    And the gateway keeps no upload

  Scenario: another identity's upload and job are not found
    Given the toolkit answers "success_report"
    And "text.pdf" is uploaded to the gateway
    When another identity asks the status of that upload
    And its job is submitted
    And another identity watches, cancels and acknowledges that job
    Then each call of the other identity failed with NotFound
    And the job, watched by its owner, succeeded

  Scenario: the upload is deleted as soon as the upstream answered
    Given the toolkit answers "error_500"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_unreachable" and the parameters "id=kleia_toolkit"
    And the gateway keeps no upload

  Scenario: the result is deleted once Kleia acknowledged it
    Given the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the gateway keeps no upload
    And the gateway keeps no job and no job event

  Scenario: a reader giving up cancels the job
    Given the toolkit answers "silence"
    When a reader asks for the text of "text.pdf" and gives up while the toolkit converts it
    Then the read fails as cancelled
    And the gateway received "Jobs/Cancel" once
    And the gateway holds the job canceled, and keeps no upload

  Scenario: a gateway silent for too long is unreachable
    Given the gateway sends its keepalive every minute
    And Kleia waits at most 300 milliseconds without news from the toolkit
    And the toolkit answers "silence"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_unreachable" and the parameters "id=kleia_toolkit"

  Scenario: an outdated toolkit is told, and nothing is uploaded to it
    Given the toolkit at the toolkit's address is an old gateway of API revision 0
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.toolkit_outdated" and the parameters "found=0; id=kleia_toolkit; required=1"
    And the old gateway received no Uploads call

  Scenario: a gateway requiring a key receives it on every call of the job
    Given the toolkit gateway requires the key "k3y-of-the-toolkit-gateway-0123456789"
    And Kleia holds the toolkit key "k3y-of-the-toolkit-gateway-0123456789" for the toolkit's address
    And the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the text holds "| North | 120 |", produced by the module "kleia_toolkit"
    And the gateway received "Uploads/Begin", "Uploads/Append", "Documents/Submit", "Jobs/Watch" and "Jobs/Ack", in that order, each carrying "Bearer k3y-of-the-toolkit-gateway-0123456789"

  Scenario Outline: a gateway requiring a key refuses <which>, and nothing is uploaded
    Given the toolkit gateway requires the key "k3y-of-the-toolkit-gateway-0123456789"
    And Kleia holds <key> for the toolkit's address
    And the toolkit answers "success_report"
    When a reader asks for the text of "text.pdf" from the extractor's test documents
    Then the read fails with the code "settings.provider_unauthorized" and the parameters "id=kleia_toolkit"
    And the gateway received no call but its Toolkit.Info
    And the toolkit's docling-serve received 0 requests

    Examples:
      | which       | key                                                |
      | a wrong key | the toolkit key "not-the-key-of-the-gateway-012345" |
      | no key      | no toolkit key                                     |
