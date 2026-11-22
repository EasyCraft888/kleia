# language: en
Feature: Plugin lifecycle
  A lifecycle failure is a lost instance. Three consecutive failures to reach
  a serving instance stop that plugin: its tools leave the registry and the
  user is notified once. A guest error that leaves the instance up does not
  count. Turning the plugin off clears the failure. Quitting does not notify.

  @E11-6
  Scenario: three start failures remove the plugin tools and notify once
    Given the plugin "weather" fails to start
    And the registry has the tool "local.weather.forecast"
    And the registry has the tool "local.other.keep"
    When the plugin "weather" is turned on
    Then the tool "local.weather.forecast" is not registered
    And the tool "local.other.keep" is registered
    And the notification "plugin.failed" was sent once for "weather"
    When the plugin "weather" loses its instance
    Then the notification "plugin.failed" was sent once for "weather"

  @E11-6
  Scenario: a guest error does not count as a crash
    Given the plugin "weather" is running with the tool "local.weather.forecast"
    When the guest tool "local.weather.forecast" returns an error
    Then the plugin "weather" has no start failures
    And the tool "local.weather.forecast" is registered

  @E11-6
  Scenario: turning a failed plugin off then on starts it from zero
    Given the plugin "weather" has failed
    When the plugin "weather" is turned off
    Then the notification "plugin.failed" was sent once for "weather"
    And the plugin "weather" is stopped
    And the tool "local.weather.forecast" is not registered
    When the plugin "weather" is turned on
    Then the tool "local.weather.forecast" is registered
    And the plugin "weather" has no start failures

  @E11-6
  Scenario: shutting down does not notify
    Given the plugin "weather" is running with the tool "local.weather.forecast"
    When the supervisor shuts down
    Then the notification "plugin.failed" was not sent
    And the plugin "weather" instance is closed
