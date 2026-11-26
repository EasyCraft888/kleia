# language: en
@E38-9
Feature: Document analysis in the settings
  The "Documents" section lists the document types under their translated
  names (PDF, Images, Office, Other), each with the ordered list of the
  modules that read it and each module's state (Ready, Not configured,
  Needs an account). The user adds a module to a type, removes it, moves
  it up or down; every change saves the whole table at once. Adding a
  remote module the user never consented to first says that those
  documents leave the computer, and saves nothing until confirmed; a
  module consented once is added without asking again. "Reset to
  defaults" restores the default table. A module is named by its id when
  it has no translated name; the modules of these scenarios are fakes.
  "Use the Kleia toolkit" is offered only when the module "kleia_toolkit"
  is registered (E38-5, documents-toolkit.feature).

  Background:
    Given the document analysis modules:
      | module    | where  | state            | consented |
      | embedded  | local  | ready            | no        |
      | cloud_ocr | remote | ready            | yes       |
      | vision    | remote | not configured   | no        |
      | hosted    | remote | needs an account | no        |
    And the routing table:
      | type   | modules             |
      | pdf    | embedded, cloud_ocr |
      | image  | vision              |
      | office | embedded            |
      | other  | hosted              |

  Scenario: each type is listed under its translated name, with its modules in order and their states
    When I open the section "Documents"
    Then the type "PDF" lists "embedded" then "cloud_ocr"
    And the type "Images" lists "vision"
    And the type "Office" lists "embedded"
    And the type "Other" lists "hosted"
    And the module "cloud_ocr" of the type "PDF" shows "Ready"
    And the module "vision" of the type "Images" shows "Not configured"
    And the module "hosted" of the type "Other" shows "Needs an account"
    And the section offers no "Use the Kleia toolkit", no module "kleia_toolkit" being registered

  Scenario Outline: "<button>" in the PDF list saves the table with PDF documents sent to <saved>
    When I open the section "Documents"
    And I click "<button>" in the type "PDF"
    Then the table is saved with pdf sent to "<saved>"

    Examples:
      | button             | saved               |
      | Move up cloud_ocr  | cloud_ocr, embedded |
      | Move down embedded | cloud_ocr, embedded |
      | Remove embedded    | cloud_ocr           |

  Scenario: adding a remote module never consented to says the documents leave the computer before saving
    When I open the section "Documents"
    And I add the module "vision" to the type "Office"
    Then the dialog "Documents leave this computer" names "vision"
    And the table is not saved yet
    When I click "Add the module"
    Then the table is saved with office sent to "embedded, vision"

  Scenario: a remote module consented once is added without asking again
    When I open the section "Documents"
    And I add the module "cloud_ocr" to the type "Office"
    Then no dialog asks for a consent
    And the table is saved with office sent to "embedded, cloud_ocr"

  Scenario: reset to defaults asks the backend to restore the default table
    When I open the section "Documents"
    And I click "Reset to defaults"
    Then the table is reset
