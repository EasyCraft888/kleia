# language: en
Feature: Testing the connection to a model provider
  A provider card shows the result of its last connection test and when it
  ran, never an assumed "Connected": a card that has no result yet is
  tested when it opens, and its "Test" button tests it again. A failed test
  says why, without a link back to the providers' settings the user is
  already in. Saving a key tests it and confirms the save with the result;
  removing a key asks for a confirmation first. The settings service of
  these scenarios is a fake; the tests run at 10:42.

  Background:
    Given the settings with the Anthropic key "sk-ant-••••7f3a", never tested

  @F1-4
  Scenario Outline: a provider never tested is tested when its card opens
    Given the test of "anthropic" lists "<models>"
    When I open the providers and models in "<language>"
    Then the card "Anthropic" shows "<testing>" until the test answers, then "<status>" and "<result>"
    And the card "Anthropic" never says "Connected"
    And the settings service tested "anthropic" once

    Examples:
      | language | models                           | testing        | status     | result                                      |
      | en       | claude-opus-5-5, claude-sonnet-5 | Testing…       | Works      | Tested at 10:42: 2 models offered.          |
      | en       | claude-opus-5-5                  | Testing…       | Works      | Tested at 10:42: 1 model offered.           |
      | fr       | claude-opus-5-5, claude-sonnet-5 | Test en cours… | Fonctionne | Testé à 10:42 : 2 modèles proposés.         |

  @F1-4
  Scenario: a failed test says why, without a link to the settings the user is in
    Given the test of "anthropic" fails with "model.unauthorized"
    When I open the providers and models in "en"
    Then the card "Anthropic" shows "Failed", "Tested at 10:42:" and "Anthropic refused the API key, or no key is saved."
    And the card "Anthropic" offers no link "Open Settings › Providers and models"

  @F1-4
  Scenario: the Test button tests the provider again
    Given the last test of "anthropic" listed "claude-opus-5-5"
    And the test of "anthropic" fails with "model.unreachable"
    When I click "Test" in the card "Anthropic"
    Then the card "Anthropic" shows "Failed", "Tested at 10:42:" and "Anthropic could not be reached: check your connection, or that its server is running."
    And the settings service tested "anthropic" once

  @F1-4
  Scenario: saving a key the provider accepts confirms the save
    Given the test of "openai" lists "gpt-5.1"
    When I save the key "sk-proj-new" for "OpenAI"
    Then the key "sk-proj-new" is saved for "openai"
    And a notification says "Key of OpenAI saved: the connection works."

  @F1-4
  Scenario: saving a key the provider refuses says the test failed
    Given the test of "openai" fails with "model.unauthorized"
    When I save the key "sk-proj-new" for "OpenAI"
    Then the key "sk-proj-new" is saved for "openai"
    And a notification says "Key of OpenAI saved, but the connection test failed: OpenAI refused the API key, or no key is saved."

  @F1-4
  Scenario: cancelling the removal of a key keeps it
    Given the last test of "anthropic" listed "claude-opus-5-5"
    When I click "Cancel" in the dialog "Remove the key of Anthropic?" opened by "Remove" in the card "Anthropic"
    Then no key is removed
    And the card "Anthropic" shows "sk-ant-••••7f3a"

  @F1-4
  Scenario: confirming the removal of a key removes it
    Given the last test of "anthropic" listed "claude-opus-5-5"
    When I click "Remove the key" in the dialog "Remove the key of Anthropic?" opened by "Remove" in the card "Anthropic"
    Then the key of "anthropic" is removed once
    And the card "Anthropic" shows its API key field
