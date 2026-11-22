# language: en
Feature: Plugin archive format
  A plugin archive is a zip the application only reads. plugin.yaml sits at
  the archive root and bin/plugin.wasm is the module. The manifest is an
  exchange format: it is checked before the plugin can be installed.

  @E11-3
  Scenario: a wasm archive with an empty capability list is accepted
    Given a wasm plugin archive "weather" with empty capabilities, empty domains, a supported configuration schema and the module "bin/plugin.wasm"
    And the archive is labelled "Weather" in "en"
    And the host offers no capability
    When the archive is opened
    Then the archive is accepted
    And the archive keeps the "en" label "Weather"

  @E11-3
  Scenario: an archive without plugin.yaml is refused
    Given a plugin archive missing "plugin.yaml"
    When the archive is opened
    Then the archive is refused with "plugin.invalid_archive"

  @E11-3
  Scenario: a privileged plugin is refused
    Given a plugin archive of type "privileged"
    When the archive is opened
    Then the archive is refused with "plugin.unsupported_type"
    And the archive parameter "type" is "privileged"

  @E11-3
  Scenario: a file under ui/ is refused
    Given a plugin archive containing "ui/panel.html"
    When the archive is opened
    Then the archive is refused with "plugin.ui_unsupported"

  @E11-3
  Scenario: a plugin that declares a domain is refused
    Given a plugin archive declaring the domain "example.com"
    When the archive is opened
    Then the archive is refused with "plugin.network_unavailable"

  @E11-3
  Scenario: a capability outside the host set is refused
    Given a plugin archive requiring the capability "net"
    And the host offers the capability "fs"
    When the archive is opened
    Then the archive is refused with "plugin.capability_unavailable"
    And the archive parameter "capability" is "net"

  @E11-3
  Scenario: a configuration schema outside the subset is refused
    Given a plugin archive whose configuration schema uses "oneOf"
    When the archive is opened
    Then the archive is refused with "form.unsupported_schema"
