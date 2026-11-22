# language: en
Feature: Local plugin install
  The user installs a zip they already have. The screen lists the plugin's
  tools and the module tools it wants. One accept or cancel. An update asks
  again only when the capability set or the module-tool set grows. Declining
  leaves the installed version in place. No permission rule is written.

  @E11-5
  Scenario: accepting an unsigned archive registers its tool and saves it enabled
    Given an unsigned install of "weather" exporting "forecast"
    When the user previews that archive
    And the picked archive is unchanged
    And the user accepts the install
    And the plugin settings are saved once
    Then the registry contains "local.weather.forecast"
    And the saved plugin "weather" is enabled
    And the saved settings have no permission rule

  @E11-5
  Scenario: cancelling an install registers nothing
    Given an unsigned install of "weather" exporting "forecast"
    When the user previews that archive
    And the user cancels the install
    Then the registry does not contain "local.weather.forecast"
    And the plugins directory has no "weather"
    And the settings file was not written

  @E11-5
  Scenario: an update that adds a module tool needs a new agreement
    Given the plugin "weather" is installed with the module tool "notes.list"
    And an unsigned update of "weather" exporting "forecast" adds the module tool "notes.create"
    When the user previews that archive
    Then the preview requires a new agreement
    When the user declines the update
    Then the installed module tools of "weather" are "notes.list"

  @E11-5
  Scenario: an update that does not grow the sets is installed without a new agreement
    Given the plugin "weather" is installed with the module tool "notes.list" and the capability "modules"
    And an unsigned update of "weather" exporting "forecast" keeps those sets
    When the user previews that archive
    Then the preview does not require a new agreement
    When the user accepts the install
    Then the installed plugin "weather" is the new archive

  @E11-5
  Scenario: preview classifies an unsigned archive as local and another author as unknown
    Given an unsigned install of "weather" exporting "forecast"
    When the user previews that archive
    Then the preview class is "local"
    Given an install of "forecast" signed by another author exporting "outlook"
    When the user previews that archive
    Then the preview class is "unknown"
