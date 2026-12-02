# language: en
@E7-10
Feature: Generated forms
  One SchemaForm renders every generated form from a JSON Schema: one row
  per field with its type, errors under the field, from ajv as the user
  types and from the backend on save.

  Background:
    Given the settings schema of the module "docker"

  Scenario: each field type has its control and its type hint
    When the form is shown
    Then the field "Host" is a text field typed "text · required"
    And the field "Retention" is a number field typed "number · days"
    And the field "Verbose" is a switch typed "boolean"
    And the field "Mode" is a choice typed "choice"
    And the field "Ignored images" is a tag list typed "pattern list"
    And the field "Token" is a secret typed "secret · keychain"

  Scenario: ajv validates the field as the user types
    When the form is shown
    And I type "0" in "Retention"
    Then the error "Must be at least 1." is shown under "Retention"

  Scenario: the backend errors are shown under their fields
    When the form is shown with the backend error "minLength" on "/host" with the limit 3
    Then the error "At least 3 characters." is shown under "Host"

  Scenario: a stored secret is masked and can be replaced
    When the form is shown with the token stored in the keychain
    Then the field "Token" shows "Stored in the keychain" and a "Replace" button

  Scenario: add a pattern to the list
    When the form is shown
    And I add "postgres:*" to "Ignored images"
    Then the value of "ignored" is ["postgres:*"]

  Scenario: the errors are translated
    When the form is shown in "fr"
    And I type "0" in "Retention"
    Then the error "Doit valoir au moins 1." is shown under "Retention"
