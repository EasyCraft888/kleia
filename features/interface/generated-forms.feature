# language: en
@E7-10
Feature: Generated forms on the backend side
  Forms are generated from JSON Schema within a supported subset (ADR 0009).
  The backend validates again and returns per-field errors carried by a
  code; secret fields go to the keychain only.

  Scenario: a configuration schema outside the subset is refused when loaded
    Given a module "odd" whose configuration schema uses "oneOf"
    When the modules are loaded
    Then the module "odd" is disabled with the error code "form.unsupported_schema" for "oneOf"

  Scenario: an invalid configuration is refused field by field
    Given a module "docker" with a required "host" and a "retention" of at least 1 day
    When the user saves the configuration {"host": "", "retention": 0}
    Then the save is refused with the error code "settings.invalid_config"
    And the field "/retention" has the error "minimum" with the limit "1"

  Scenario: a secret field is stored in the keychain, never in the file
    Given a module "docker" with a required "host" and a "retention" of at least 1 day
    When the user saves the configuration {"host": "tcp://x", "token": "s3cr3t-value"}
    Then the keychain holds "s3cr3t-value" under "module/docker/token"
    And the configuration file does not contain "s3cr3t-value"

  Scenario: arguments edited in the validation dialog are validated again
    Given the tool "tasks.create" requires a "title" of at least 3 characters and asks for validation
    When the user approves it with the edited arguments {"title": "x"}
    Then the call ends with the status "invalid_args"
    And the tool did not run
