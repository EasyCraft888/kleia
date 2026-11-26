# language: en
@E38-9
Feature: Document analysis settings
  The "Documents" section of the settings shows, for each document type
  (pdf, image, office, other), the ordered list of the modules that read
  it, and each module with its state (ready, not configured, needs an
  account) and whether it is remote. The user changes the lists there or
  in the configuration file, under documents.routes; with no table, Kleia
  uses its default one, which sends no type to any module (Kleia embeds no
  reader, E38-18). A table naming a module this build lacks, such as the
  removed "embedded" reader, still loads: the id is left out of its type,
  which then reads with its next module or is not configured.
  Every change rebuilds the router that reads the attachments. Adding a
  remote module to any type stores the user's consent to it, dated,
  under documents.consented: a module consented once is not asked again
  for another type. "Reset to defaults" restores the default table and
  keeps the consents. A change writes one line to the application log,
  module ids only. The modules of these scenarios are fakes, none reaches
  the network.

  Background:
    Given Kleia's document analysis modules are:
      | module        | where  | state            |
      | kleia_toolkit | local  | ready            |
      | cloud_ocr     | remote | ready            |
      | vision        | remote | not configured   |
      | hosted        | remote | needs an account |
    And the user's configuration file has no document analysis settings

  @E38-18
  Scenario: with no table, the section shows the default one, no module for any type, and the state of each module
    When the user opens the document analysis settings
    Then the section lists the modules of each type:
      | type   | modules |
      | pdf    |         |
      | image  |         |
      | office |         |
      | ebook  |         |
      | other  |         |
    And the section shows the modules:
      | module        | remote | state            | consented |
      | kleia_toolkit | no     | ready            | no        |
      | cloud_ocr     | yes    | ready            | no        |
      | vision        | yes    | not configured   | no        |
      | hosted        | yes    | needs an account | no        |

  Scenario: removing the only module of Office documents makes an attached docx refused, naming the type
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through the routing table of its settings
    And the user sent office documents to "kleia_toolkit" in the settings
    And the user removed the module "kleia_toolkit" from office documents in the settings
    And the user's disk holds the file "minutes.docx" with a Word document of 3 lines
    When the interface registers the path of "minutes.docx"
    Then the registration is refused with the code "document_analysis.not_configured" and the parameters:
      | type | office |
    And no attachment is stored

  Scenario: adding a remote module stores the consent to it, dated, and logs the change
    Given the application log is captured
    And the date is "2026-11-26T09:00:00Z"
    When the user sends pdf documents to "cloud_ocr" then "kleia_toolkit" in the settings
    Then the configuration file sends pdf documents to "cloud_ocr" then "kleia_toolkit"
    And the configuration file records the consent to the module "cloud_ocr" on "2026-11-26T09:00:00Z"
    And the application log records 1 document analysis change, from "" to "pdf=cloud_ocr,kleia_toolkit"

  Scenario: a remote module consented once keeps its first consent when added to another type
    Given the date is "2026-11-26T09:00:00Z"
    And the user sent pdf documents to "cloud_ocr" in the settings
    And the date is "2026-11-27T10:00:00Z"
    When the user sends image documents to "cloud_ocr" in the settings
    Then the configuration file records the consent to the module "cloud_ocr" on "2026-11-26T09:00:00Z"
    And the section shows the module "cloud_ocr" as consented

  Scenario: reset to defaults restores the default table, keeps the consents and logs the change
    Given the date is "2026-11-26T09:00:00Z"
    And the user sent pdf documents to "cloud_ocr" in the settings
    And the application log is captured
    When the user resets the document analysis settings to their defaults
    Then the configuration file sends pdf documents to no module
    And the configuration file sends office documents to no module
    And the configuration file records the consent to the module "cloud_ocr" on "2026-11-26T09:00:00Z"
    And the application log records 1 document analysis change, from "pdf=cloud_ocr" to ""

  Scenario: saving the same table again logs nothing
    Given the user sent pdf documents to "cloud_ocr" in the settings
    And the application log is captured
    When the user sends pdf documents to "cloud_ocr" in the settings
    Then the application log records 0 document analysis changes

  Scenario: a hand-written table and its consents are read from the configuration file
    Given an approved configuration file containing:
      """yaml
      version: 1
      documents:
        routes:
          pdf: [cloud_ocr, kleia_toolkit]
          office: [kleia_toolkit]
          image: []
          other: []
        consented:
          cloud_ocr: 2026-11-26T09:00:00Z
      """
    When the application loads the configuration
    Then the loaded configuration sends pdf documents to "cloud_ocr" then "kleia_toolkit"
    And the loaded configuration records the consent to the module "cloud_ocr" on "2026-11-26T09:00:00Z"

  Scenario: a table naming an unknown document type is a problem of the file
    Given a configuration file containing:
      """yaml
      version: 1
      documents:
        routes:
          scans: [kleia_toolkit]
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "scans"
    And the application starts in safe mode

  @E38-18
  Scenario: a configuration file still naming the removed embedded reader loads, the id left out
    Given an approved configuration file containing:
      """yaml
      version: 1
      documents:
        routes:
          pdf: [embedded, kleia_toolkit]
          office: [embedded]
      """
    When the application loads the configuration
    And Kleia builds its document analysis router from the loaded configuration
    Then the router leaves out "pdf/embedded" and "office/embedded"
    And the router reads pdf documents with the module "kleia_toolkit"
    And the router answers office documents with the code "document_analysis.not_configured" and the type "office"
