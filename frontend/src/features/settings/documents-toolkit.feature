# language: en
@E38-5
Feature: The Kleia toolkit in the document analysis settings
  The "Documents" section offers "Use the Kleia toolkit" once the module
  "kleia_toolkit" is registered: it sends every document type to the
  toolkit alone and saves the whole table at once, through the same path
  as any change. A toolkit on this computer is not remote: the table is
  saved with no question. A toolkit on another host, not trusted, is
  remote: if the user never consented to it, the section first says that
  the documents leave the computer, and saves nothing until confirmed.
  Without the module, the section offers no such button. The modules of
  these scenarios are fakes.

  Background:
    Given the routing table:
      | type   | modules  |
      | pdf    | docling  |
      | image  |          |
      | office | docling  |
      | other  |          |

  Scenario: with the toolkit on this computer, "Use the Kleia toolkit" sends every type to it with no question
    Given the document analysis modules:
      | module        | where  | state | consented |
      | docling       | local  | ready | no        |
      | kleia_toolkit | local  | ready | no        |
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    Then no dialog asks for a consent
    And the table is saved with every type sent to "kleia_toolkit", with no consent recorded

  Scenario: with the toolkit on another host, "Use the Kleia toolkit" says the documents leave the computer before saving
    Given the document analysis modules:
      | module        | where  | state | consented |
      | docling       | local  | ready | no        |
      | kleia_toolkit | remote | ready | no        |
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    Then the dialog "Documents leave this computer" names "Kleia toolkit"
    And the table is not saved yet
    When I click "Use the toolkit" in the dialog
    Then the table is saved with every type sent to "kleia_toolkit", after the consent to "kleia_toolkit"

  Scenario: cancelling the question about the remote toolkit saves nothing
    Given the document analysis modules:
      | module        | where  | state | consented |
      | docling       | local  | ready | no        |
      | kleia_toolkit | remote | ready | no        |
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    And I click "Cancel" in the dialog
    Then no dialog asks for a consent
    And the table is not saved yet

  Scenario: a remote toolkit consented once is used with no question
    Given the document analysis modules:
      | module        | where  | state | consented |
      | docling       | local  | ready | no        |
      | kleia_toolkit | remote | ready | yes       |
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    Then no dialog asks for a consent
    And the table is saved with every type sent to "kleia_toolkit", with no consent recorded

  Scenario: the toolkit's module is shown under its translated name
    Given the document analysis modules:
      | module        | where  | state | consented |
      | docling       | local  | ready | no        |
      | kleia_toolkit | local  | ready | no        |
    When I open the section "Documents"
    Then the module "kleia_toolkit" is offered as "Kleia toolkit" for the type "PDF"
