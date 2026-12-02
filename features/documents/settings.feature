# language: en
@E38-9
Feature: Document analysis settings
  The "Documents" section of the settings tells who reads documents: the
  Kleia toolkit, the only reader (ADR 0086), or no one, the default (Kleia
  embeds no reader, E38-18). It shows the document types the toolkit reads
  and whether the documents leave this computer for the toolkit's address.
  The user chooses the toolkit there, in the setup wizard or in the
  configuration file, under documents.provider: there is no table to fill.
  Every change rebuilds the gate that reads the attachments.

  Choosing a toolkit on another computer first stores the user's consent
  to it, dated, under documents.consented: a consent given once keeps its
  date, and choosing no one keeps it. A toolkit on another computer chosen
  without that consent, in a file edited by hand, is shown waiting for it
  and reads nothing. A change writes one line to the application log, with
  the provider ids only. The toolkit of these scenarios is a fake, it does
  not reach the network.

  Background:
    Given Kleia's document analysis reads "pdf, image, office, ebook" documents with the Kleia toolkit
    And the user's configuration file has no document analysis settings

  @E38-18 @E47-10
  Scenario: with no choice, the section shows no reader, the types the toolkit reads, and that they stay on this computer
    When the user opens the document analysis settings
    Then the section shows no one as the reader of documents
    And the section shows the toolkit reads "pdf, image, office, ebook" documents, staying on this computer

  @E47-10
  Scenario: choosing the toolkit on this computer asks no consent, and logs the change
    Given the application log is captured
    When the user chooses the Kleia toolkit to read documents in the settings
    And the user opens the document analysis settings
    Then the section shows the Kleia toolkit as the reader of documents
    And the configuration file names "kleia_toolkit" as the reader of documents
    And the configuration file records no consent to the module "kleia_toolkit"
    And the application log records 1 document analysis change, from "" to "kleia_toolkit"

  @E47-10
  Scenario: choosing no one again makes an attached docx refused, naming the type
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And Kleia reads attached documents through the document analysis of its settings
    And the user chose the Kleia toolkit to read documents in the settings
    And the user chose no one to read documents in the settings
    And the user's disk holds the file "minutes.docx" with a Word document of 3 lines
    When the interface registers the path of "minutes.docx"
    Then the registration is refused with the code "document_analysis.not_configured" and the parameters:
      | type | office |
    And no attachment is stored

  Scenario: choosing a toolkit on another computer stores the consent to it, dated, and logs the change
    Given the Kleia toolkit of the settings is on another computer
    And the application log is captured
    And the date is "2026-11-26T09:00:00Z"
    When the user opens the document analysis settings
    Then the section shows the toolkit reads "pdf, image, office, ebook" documents, leaving this computer
    When the user chooses the Kleia toolkit to read documents in the settings, consenting
    Then the configuration file names "kleia_toolkit" as the reader of documents
    And the configuration file records the consent to the module "kleia_toolkit" on "2026-11-26T09:00:00Z"
    And the section shows the toolkit as consented
    And the application log records 1 document analysis change, from "" to "kleia_toolkit"

  Scenario: a consent given once keeps its date, and choosing no one keeps it
    Given the Kleia toolkit of the settings is on another computer
    And the date is "2026-11-26T09:00:00Z"
    And the user chose the Kleia toolkit to read documents in the settings, consenting
    And the date is "2026-11-27T10:00:00Z"
    And the application log is captured
    When the user chooses no one to read documents in the settings
    Then the configuration file names no one as the reader of documents
    And the configuration file records the consent to the module "kleia_toolkit" on "2026-11-26T09:00:00Z"
    And the application log records 1 document analysis change, from "kleia_toolkit" to ""
    When the user chooses the Kleia toolkit to read documents in the settings, consenting
    Then the configuration file records the consent to the module "kleia_toolkit" on "2026-11-26T09:00:00Z"

  @E47-10
  Scenario: a toolkit on another computer chosen without the consent waits for it, and an attached docx is refused
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And the Kleia toolkit of the settings is on another computer
    And Kleia reads attached documents through the document analysis of its settings
    And the user chose the Kleia toolkit to read documents in the settings
    And the user's disk holds the file "minutes.docx" with a Word document of 3 lines
    When the interface registers the path of "minutes.docx"
    Then the registration is refused with the code "document_analysis.not_configured" and the parameters:
      | type | office |
    And the section shows the toolkit as waiting for the user's consent

  Scenario: choosing the same reader again logs nothing
    Given the user chose the Kleia toolkit to read documents in the settings
    And the application log is captured
    When the user chooses the Kleia toolkit to read documents in the settings
    Then the application log records 0 document analysis changes

  Scenario: a hand-written choice and its consent are read from the configuration file
    Given an approved configuration file containing:
      """yaml
      version: 1
      documents:
        provider: kleia_toolkit
        consented:
          kleia_toolkit: 2026-11-26T09:00:00Z
      """
    When the application loads the configuration
    Then the loaded configuration names "kleia_toolkit" as the reader of documents
    And the loaded configuration records the consent to the module "kleia_toolkit" on "2026-11-26T09:00:00Z"

  @E47-10
  Scenario: a reader other than the Kleia toolkit is a problem of the file
    Given a configuration file containing:
      """yaml
      version: 1
      documents:
        provider: cloud_ocr
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "cloud_ocr"
    And the application starts in safe mode
