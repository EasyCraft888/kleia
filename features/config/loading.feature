# language: en
Feature: Loading the configuration
  The configuration is a YAML file kept in the user's configuration folder.
  An invalid file does not prevent starting: the application explains each
  problem and starts in safe mode, where nothing is enabled and everything
  is to be confirmed. Once loaded, the configuration is frozen. Each module
  checks its own configuration with its schema.

  @E5-1
  Scenario: an invalid file starts the application in safe mode with a clear error
    Given a configuration file containing:
      """yaml
      version: 1
      allowed_folders:
        - Documents
      permissions:
        - pattern: "files.*"
          level: always
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "permissions[0]"
    And the message mentions "niveau invalide"
    And the application starts in safe mode

  @E5-1
  Scenario: a syntax error is explained
    Given a configuration file containing:
      """yaml
      version: 1
      permissions: [
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "syntaxe"
    And the application starts in safe mode

  @E5-1
  Scenario: an unknown key is reported
    Given a configuration file containing:
      """yaml
      version: 1
      authorised_folders:
        - Documents
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "authorised_folders"
    And the application starts in safe mode

  @E5-1
  Scenario: the loaded configuration is frozen
    Given an approved configuration file containing:
      """yaml
      version: 1
      allowed_folders:
        - Documents
      permissions:
        - pattern: files.delete
          level: confirm
      modules:
        files:
          enabled: true
          config:
            max_size_mb: 10
      notifications:
        sources:
          email: true
      """
    When the application loads the configuration
    And a component modifies the copy of the configuration it received
    Then the configuration in force is still the approved file's
    And a new load still gives the approved file's

  @E5-5
  Scenario Outline: a module whose configuration does not match is disabled
    Given the module "files" whose configuration follows the schema:
      """json
      {
        "type": "object",
        "properties": {
          "max_size_mb": {"type": "integer", "minimum": 1}
        },
        "additionalProperties": false
      }
      """
    And the module "notes" with no particular configuration
    And an approved configuration file containing:
      """yaml
      version: 1
      modules:
        files:
          config: <configuration>
      """
    When the application loads the configuration
    Then the module "files" is disabled with a message that mentions "modules.files.config"
    And the message mentions "<field>"
    And the module "notes" is active

    Examples:
      | configuration      | field        |
      | {max_size_mb: ten} | /max_size_mb |
      | {max_size_mb: 0}   | /max_size_mb |
      | {size_limit: 10}   | size_limit   |

  @E5-5
  Scenario: a module whose configuration matches stays active
    Given the module "files" whose configuration follows the schema:
      """json
      {
        "type": "object",
        "properties": {
          "max_size_mb": {"type": "integer", "minimum": 1}
        },
        "additionalProperties": false
      }
      """
    And an approved configuration file containing:
      """yaml
      version: 1
      modules:
        files:
          config:
            max_size_mb: 50
      """
    When the application loads the configuration
    Then the module "files" is active
