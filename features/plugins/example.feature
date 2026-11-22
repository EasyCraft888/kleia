# language: en
Feature: Installed plugin example
  An accepted plugin is installed from a zip the user already has, then
  called, refused, and stopped through the installer, the Wasm host, the
  registry, Command, and the supervisor. The example is not bundled in
  the application.

  @E11-8
  Scenario: an accepted plugin's tool runs and the model receives the guest text
    Given an example archive "echo" exporting "echo"
    When the user previews and accepts the example
    And the example allows "local.echo.echo"
    When the model calls the example tool "local.echo.echo"
    Then the example returns "sunny"

  @E11-8
  Scenario: the same tool, when forbidden, does not enter the guest
    Given an example archive "echo" exporting "echo"
    When the user previews and accepts the example
    And the example forbids "local.echo.echo"
    When the model calls the example tool "local.echo.echo"
    Then the example guest was not entered
    And the example journal records "local.echo.echo" as "forbidden" and "not_run"

  @E11-8
  Scenario: the guest calling a module tool that was not accepted does not run that command
    Given an example archive "echo" that calls "files.write" and accepts "files.read"
    When the user previews and accepts the example
    And the example registers the module tool "files.write"
    And the example allows "local.echo.forecast"
    When the model calls the example tool "local.echo.forecast"
    Then the example command "files.write" did not run
    And the example returns "sunny"

  @E11-8
  Scenario: three losses remove the tools and send one plugin.failed
    Given an example archive "echo" exporting "echo"
    When the user previews and accepts the example
    And the example plugin "echo" is started
    When the example plugin "echo" is lost three times
    Then the example tool "local.echo.echo" is not registered
    And one "plugin.failed" names only "echo"
    When the example plugin "echo" is turned off and on
    Then the example tool "local.echo.echo" is registered
