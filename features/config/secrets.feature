# language: en
Feature: Secrets
  API keys and passwords are kept in the system keychain (macOS Keychain,
  Windows Credential Manager, Secret Service on Linux). An environment
  variable takes over when the keychain does not hold the secret or is not
  available. The configuration file only holds references, and no message,
  hence no journal, reproduces a key.

  @E5-2
  Scenario: Kleia's environment variable takes over from the keychain
    Given a simulated, empty system keychain
    And the environment variable "KLEIA_SECRET_EMAIL_PERSONAL" is "test-password"
    When the application reads the secret "email/personal"
    Then it gets the value "test-password"

  @E5-2
  Scenario: the provider's usual variable takes over from the keychain
    Given a simulated, empty system keychain
    And the environment variable "ANTHROPIC_API_KEY" is "key-from-the-environment"
    When the application reads the secret "provider/anthropic"
    Then it gets the value "key-from-the-environment"

  @E5-2
  Scenario: the keychain takes precedence over the environment
    Given a simulated, empty system keychain
    And the secret "provider/anthropic" is stored in the keychain with the value "key-from-the-keychain"
    And the environment variable "ANTHROPIC_API_KEY" is "key-from-the-environment"
    When the application reads the secret "provider/anthropic"
    Then it gets the value "key-from-the-keychain"

  @E5-2
  Scenario: an unavailable keychain does not prevent using the environment
    Given an unavailable system keychain
    And the environment variable "KLEIA_SECRET_PROVIDER_ANTHROPIC" is "key-from-the-environment"
    When the application reads the secret "provider/anthropic"
    Then it gets the value "key-from-the-environment"

  @E5-2
  Scenario: a secret not found tells which variable to set
    Given an unavailable system keychain
    When the application reads the secret "email/personal"
    Then the secret is not found
    And the message mentions "KLEIA_SECRET_EMAIL_PERSONAL"

  @E5-2
  Scenario: the configuration file only holds the key's reference
    Given a simulated, empty system keychain
    And the secret "provider/anthropic" is stored in the keychain with the value "sk-ant-api03-TEST-KEY-0123456789"
    When the application saves a provider "anthropic" whose key is "provider/anthropic"
    Then the configuration file contains the text "provider/anthropic"
    And the configuration file does not contain the text "sk-ant-api03-TEST-KEY-0123456789"

  @E5-2
  Scenario: the application refuses to write a plain-text key in the file
    When the application saves a provider "anthropic" whose key is "sk-ant-api03-TEST-KEY-0123456789"
    Then saving is refused
    And the message mentions "keychain"
    And the message does not contain "TEST-KEY"
    And the configuration file does not contain the text "sk-ant-api03-TEST-KEY-0123456789"

  @E5-2
  Scenario: a key pasted in plain text in the file is refused without being copied
    Given a configuration file containing:
      """yaml
      version: 1
      providers:
        - id: anthropic
          kind: anthropic
          api_key: sk-ant-api03-TEST-KEY-0123456789
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "an API key is written in clear text"
    And the message does not contain "TEST-KEY"
    And the application starts in safe mode

  @E5-2
  Scenario: a keychain error never reproduces the key
    Given a failing system keychain that copies "sk-ant-api03-TEST-KEY-0123456789" into its errors
    When the application saves the secret "provider/anthropic" with the value "sk-ant-api03-TEST-KEY-0123456789"
    Then saving fails
    And the message mentions "provider/anthropic"
    And the message does not contain "TEST-KEY"

  # Uses the real keychain, missing in CI: run it by hand with
  # go test ./internal/acceptance/ -godog.tags=@system-keychain
  @E5-2 @system-keychain
  Scenario: round trip in the real system keychain
    Given the real system keychain
    When the application saves the secret "kleia-acceptance/round-trip" with the value "test-value"
    And the application reads the secret "kleia-acceptance/round-trip"
    Then it gets the value "test-value"
    When the application deletes the secret "kleia-acceptance/round-trip"
    And the application reads the secret "kleia-acceptance/round-trip"
    Then the secret is not found
