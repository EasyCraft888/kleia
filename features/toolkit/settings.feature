# language: en
@E38-21
Feature: The Kleia toolkit endpoint in the settings
  The "Kleia toolkit" section of the settings (ADR 0065) holds the
  toolkit's base URL, http://127.0.0.1:8765 by default (the stack of
  E38-20), and whether it is trusted. It tells whether the toolkit's
  gateway answers its grpc.health.v1 check (ADR 0084), asked apart from the
  section so that a toolkit that does not answer never holds the settings. Transcription, document
  analysis (the module "kleia_toolkit" of the routing table) and embedding
  each choose the toolkit in their own section, by the name
  "kleia_toolkit", with no model, through the same validation and log line
  as any other choice.

  Off loopback and not trusted, the content of the capabilities that use
  the toolkit leaves the computer: saving such an address asks the ADR 0057
  consent once for all of them, recorded, dated, for each. A new address
  withdraws the consents given for the previous one, and Kleia sends
  nothing through a toolkit off loopback that holds no consent, even when
  the configuration file was edited by hand.

  The scenarios drive the Wails services of the sections on a real
  configuration file, and the fake toolkit is the real gateway on an
  in-memory gRPC listener.

  Background:
    Given the toolkit settings over a configuration file, the clock reading "2026-11-26T09:00:00Z"

  Scenario: the section starts on the address of the local stack
    When the user opens the toolkit section
    Then the toolkit section shows no address, the default "http://127.0.0.1:8765", not trusted, staying on this computer
    And the toolkit section names no capability using the toolkit

  Scenario: the user sets the toolkit's base URL
    Given the application log is captured
    When the user saves the toolkit address "http://localhost:9000/", not trusted, without consenting
    Then the configuration file holds the toolkit address "http://localhost:9000", not trusted
    And the application log records 1 toolkit endpoint change, naming no address

  Scenario: an address that is not http or https is refused
    When the user saves the toolkit address "ftp://toolkit.example.com", not trusted, without consenting
    Then the toolkit save is refused with the code "settings.invalid_url"
    And the configuration file holds no toolkit address

  @E45-1
  Scenario: the section tells that the toolkit's gateway answers its health check
    Given a fake Kleia gateway answering grpc.health.v1 is the toolkit address
    When the user opens the toolkit section
    Then the fake gateway received no call
    When the section asks whether the toolkit answers
    Then the toolkit answers grpc.health.v1

  @E45-1
  Scenario: the section tells that a stopped gateway does not answer
    Given a fake Kleia gateway answering grpc.health.v1 is the toolkit address
    And the fake gateway of the section is stopped
    When the section asks whether the toolkit answers
    Then the toolkit does not answer grpc.health.v1

  Scenario Outline: the sections offer the toolkit at "<url>", <trust>, <where>
    Given the toolkit address "<url>", <trust>, is saved in the file
    When the user opens the transcription, semantic search and documents sections
    Then each section offers the Kleia toolkit, <where>

    Examples:
      | url                         | trust       | where                  |
      | http://127.0.0.1:8765       | not trusted | staying on this computer |
      | https://toolkit.example.com | not trusted | leaving this computer  |
      | https://toolkit.example.com | trusted     | staying on this computer |

  Scenario Outline: <capability> chooses the toolkit, with no model
    Given the application log is captured
    When the user chooses the Kleia toolkit for <capability> in its section
    Then the configuration file names "kleia_toolkit" for <capability>, with no model
    And the application log records the "<logged>" choice changed to "kleia_toolkit"
    And the toolkit section names <capability> as using the toolkit

    Examples:
      | capability        | logged            |
      | transcription     | transcription     |
      | document analysis | document_analysis |
      | embedding         | embedding         |

  Scenario: an address off loopback asks the consent of the capabilities using the toolkit
    Given transcription, document analysis and embedding use the toolkit on this computer
    When the user saves the toolkit address "https://toolkit.example.com", not trusted, without consenting
    Then the toolkit save is refused with the code "settings.consent_required"
    And the configuration file holds no toolkit address
    When the user saves the toolkit address "https://toolkit.example.com", not trusted, consenting
    Then the configuration file holds the toolkit address "https://toolkit.example.com", not trusted
    And the configuration file records the toolkit consents of transcription, document analysis and embedding on "2026-11-26T09:00:00Z"
    And the transcription consent is for the address "https://toolkit.example.com/v1"

  Scenario: a trusted address off loopback asks no consent
    Given transcription, document analysis and embedding use the toolkit on this computer
    When the user saves the toolkit address "https://toolkit.example.com", trusted, without consenting
    Then the configuration file holds the toolkit address "https://toolkit.example.com", trusted
    And the configuration file records no toolkit consent

  Scenario: with no capability using the toolkit, an address off loopback asks no consent
    When the user saves the toolkit address "https://toolkit.example.com", not trusted, without consenting
    Then the configuration file holds the toolkit address "https://toolkit.example.com", not trusted
    And the configuration file records no toolkit consent

  Scenario: a new address withdraws the consents given for the previous one
    Given transcription, document analysis and embedding use the toolkit at "https://old.example.com", with their consents
    When the user saves the toolkit address "http://127.0.0.1:8765", not trusted, without consenting
    Then the configuration file records no toolkit consent

  Scenario: a toolkit moved off loopback by hand sends nothing without a consent
    Given transcription, document analysis and embedding use the toolkit on this computer
    And the configuration file is edited by hand to move the toolkit to "https://toolkit.example.com", and the change approved
    When Kleia builds the transcriber, the embedder and the document router from the settings
    Then the transcriber is refused with the code "settings.consent_required"
    And the embedder is refused with the code "knowledge.embedder_consent_required"
    And the document router reads no document through "kleia_toolkit", sending nothing
