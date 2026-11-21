# language: en
@E7-9
Feature: Settings through the interface
  The settings screen is the only way to change the permissions; a change
  is saved to the configuration file and applies to the security core at
  once. API keys go to the keychain, never to the file.

  Scenario: a permission changed in the settings applies at once
    Given the settings set "tasks.create" to "confirm"
    When the user sets "tasks.create" to "auto" in the settings
    Then the next call to "tasks.create" runs without validation
    And the configuration file holds the rule "tasks.create" at "auto"

  Scenario: an invalid pattern is refused with a code and nothing changes
    Given the settings set "tasks.create" to "confirm"
    When the user saves the pattern "x*y" in the settings
    Then the settings refuse it with the error code "settings.invalid_pattern"
    And the configuration file holds the rule "tasks.create" at "confirm"

  Scenario: an API key goes to the keychain, the file keeps a reference
    Given the settings set "tasks.create" to "confirm"
    When the user saves the key "sk-ant-api03-abcdefgh7f3a" for "anthropic"
    Then the keychain holds the key under "provider/anthropic"
    And the configuration file references "provider/anthropic" without the key
    And the settings show the key as "sk-ant-••••7f3a"
