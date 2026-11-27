# language: en
@E7-9
Feature: Settings
  The settings are the only way to change the permissions. Providers,
  masked API keys, allowed folders, notifications, budget and the interface
  language are set there; errors come from backend codes.

  Background:
    Given the settings with the Anthropic key "sk-ant-••••7f3a" and the rule "files.delete" set to "confirm"

  Scenario: a stored key is masked, a missing one can be saved to the keychain
    When I open the section "Providers and models"
    Then the provider "Anthropic" shows "sk-ant-••••7f3a" and "macOS Keychain"
    And the provider "OpenRouter" is "Not configured"
    When I save the key "sk-or-v1-secret" for "OpenRouter"
    Then the key of "openrouter" is sent to the keychain

  Scenario: override a provider address
    When I open the section "Providers and models"
    And I set the address of "Ollama" to "http://nas.local:11434/v1"
    Then the address of "ollama" is saved as "http://nas.local:11434/v1"

  Scenario: change the rule of a permission
    When I open the section "Permissions"
    Then the reminder "In a tainted conversation, everything goes through validation, whatever the rule." is shown
    And the rule "files.delete" is listed under "Files"
    When I set "files.delete" to "Forbidden"
    Then the permissions are saved with "files.delete" set to "forbidden"

  Scenario: an invalid pattern is refused with its code
    Given the backend refuses the pattern "x*y"
    When I open the section "Permissions"
    And I add the pattern "x*y"
    Then the error "The pattern “x*y” is invalid." is shown

  @E26-4
  Scenario: the permissions say how a change reaches the open conversations
    When I open the section "Permissions"
    Then the notice "Loosening a rule applies to new conversations only, and to a conversation you reset to your defaults. Tightening a rule applies at once, in every conversation; a tool trusted even when contaminated (below) keeps running without asking unless you forbid it or revoke it." is shown

  Scenario: allow a folder
    When I open the section "Allowed folders"
    And I add the folder "~/Documents"
    Then the folders are saved with "~/Documents"

  Scenario: set the monthly budget
    When I open the section "Budget"
    And I set the monthly budget to 20
    Then the budget is saved at 20 "EUR"

  Scenario: turn off system notifications
    When I open the section "Notifications"
    And I turn off "System notifications"
    Then the notifications are saved with system notifications off

  Scenario: choose the interface language
    When I open the section "General"
    And I choose the language "Français"
    Then the language "fr" is stored in the settings

  @E13-27
  Scenario: turn off the summary of the commands to confirm
    When I open the section "General"
    And I turn off "Summarize the commands to confirm"
    Then the summary of the commands is saved off

  Scenario: the settings are translated
    When the settings are shown in "fr"
    Then the navigation lists "Fournisseurs et modèles", "Dossiers autorisés" and "Modules et plugins"

  @E7-10
  Scenario: a module page is generated from its configuration schema
    Given the module "docker" whose schema has a required "host" and a secret "token" stored in the keychain
    When I open its settings page
    Then the field "Host" is typed "text · required"
    And the field "Token" shows "Stored in the keychain"
    When the backend refuses the save with "minLength" on "/host" with the limit 3
    And I click "Save"
    Then the error "At least 3 characters." is shown under "Host"

  @E37-3
  Scenario: choose how many sub-agents work at once
    When I open the section "Sub-agents"
    Then the number of sub-agents at once is 3
    When I set the number of sub-agents at once to 5
    Then the sub-agents setting is saved at 5

  @E37-3
  Scenario: a number of sub-agents at once out of range is refused with its message
    Given the backend refuses 9 sub-agents at once
    When I open the section "Sub-agents"
    And I set the number of sub-agents at once to 9
    Then the error "Choose between 1 and 8 sub-agents at once." is shown

  @E39-2
  Scenario: the catalog's agents are listed with their description, the Standard mark and a switch
    Given the catalog's agents in the settings:
      | agent    | description                                                     | standard | enabled |
      | research | Searches the web and your notes, then reports sourced findings. | yes      | yes     |
      | review   | Reviews a document and lists what to fix.                       | yes      | no      |
    When I open the section "Sub-agents"
    Then the list "Agents" shows, in this order:
      | agent    | description                                                     | mark     | switch |
      | research | Searches the web and your notes, then reports sourced findings. | Standard | on     |
      | review   | Reviews a document and lists what to fix.                       | Standard | off    |

  @E39-2
  Scenario: turning an agent off saves it at once
    Given the catalog's agents in the settings:
      | agent    | description                                                     | standard | enabled |
      | research | Searches the web and your notes, then reports sourced findings. | yes      | yes     |
    When I open the section "Sub-agents"
    And I turn off "Enable the agent research"
    Then the agent "research" is saved turned off
    And the switch "Enable the agent research" is off

  @E39-2
  Scenario: a refused switch shows its message and goes back
    Given the catalog's agents in the settings:
      | agent    | description                                                     | standard | enabled |
      | review   | Reviews a document and lists what to fix.                       | yes      | no      |
    And the backend refuses to switch the agent "review" with the code "subagent.unknown_agent"
    When I open the section "Sub-agents"
    And I turn on "Enable the agent review"
    Then the error "There is no agent “review” in the catalog." is shown
    And the switch "Enable the agent review" is off
