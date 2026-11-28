# language: en
@E30-3
Feature: The Permissions section of the project page
  A project holds permission rules, a ceiling under the user's over its
  conversations, and its own "even when contaminated" permissions (ADR
  0082). The section lists every tool with its level in the project and the
  user's default; a level looser than the user's is not offered.

  Background:
    Given the project "Acme" whose tools are:
      | tool       | level   | default | allowed                 |
      | files.read | auto    | auto    | auto, confirm, forbidden |
      | email.send | confirm | confirm | confirm, forbidden       |
      | files.write | confirm | auto    | auto, confirm, forbidden |

  Scenario: the section marks a tool the project sets apart from the user's default
    When the project page shows its Permissions section
    Then "files.write" reads "Your default: Automatic"
    And "files.read" has no mark of its own

  Scenario: changing a level saves it for the project
    When the project page shows its Permissions section
    And I set "files.read" to "Ask"
    Then the project's level of "files.read" is saved as "confirm"

  Scenario: a level looser than the user's cannot be chosen
    When the project page shows its Permissions section
    Then "Automatic" cannot be chosen for "email.send"

  Scenario: the project's "even when contaminated" permissions are edited on its page
    When the project page shows its Permissions section
    And I add "files.write" to the tools trusted even when contaminated
    Then the project trusts "files.write" even when contaminated
