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

  Scenario: the settings are translated
    When the settings are shown in "fr"
    Then the navigation lists "Fournisseurs et modèles", "Dossiers autorisés" and "Modules et plugins"
