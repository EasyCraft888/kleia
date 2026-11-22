# language: en
Feature: Plugin signatures
  An archive is signed with Ed25519 over its exact zip bytes. plugin.sig
  sits next to plugin.zip. Accepting a plugin stores the verified public
  key beside that plugin's capabilities. Trusting a key stores it on the
  trust list. Revoking a key clears both in one settings save.

  @E11-4
  Scenario: an unsigned archive is signed with the machine key
    Given an unsigned plugin archive "weather"
    When the archive is installed
    Then the source archive is unchanged
    And the machine key is stored under "plugin/machine"
    And the installed copy is signed by that key
    And the installed copy classifies as "local"

  @E11-4
  Scenario: a signature that does not verify is refused
    Given a plugin archive "weather" with a signature that does not verify
    When the archive is installed
    Then the install is refused with "plugin.invalid_signature"
    And the plugin directory "weather" is absent

  @E11-4
  Scenario: an archive signed by another key is copied unchanged
    Given a plugin archive "weather" signed by another key
    When the archive is installed
    Then the installed archive and signature match the source bytes
    And the installed copy classifies as "untrusted" and is not accepted

  @E11-4
  Scenario: accepting a plugin accepts only that plugin
    Given a plugin archive "weather" signed by another key
    And the archive is installed
    When the plugin "weather" is accepted
    And a plugin archive "forecast" signed by the same key is installed
    Then the plugin "weather" classifies as "untrusted" and is accepted
    And the plugin "forecast" classifies as "untrusted" and is not accepted

  @E11-4
  Scenario: revoking a key clears the trust list and every matching marker
    Given the plugins "weather" and "forecast" are accepted under one key
    And the plugin "notes" is accepted under another key
    And the first key is on the trust list
    When that key is revoked
    And the settings are saved once
    Then the saved trust list is empty
    And the plugins "weather" and "forecast" have no accepted key
    And the plugin "notes" keeps its accepted key
