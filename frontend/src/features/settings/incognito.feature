# language: en
@E15-6
Feature: Incognito settings
  The Incognito section of the settings holds the three switches of the mode.
  Each one says what is lost while incognito is on. A change is saved at once
  and applies from the next activation: the switches are frozen when the mode
  is turned on (ADR 0036).

  Background:
    Given the incognito settings are Audit log "on", History "on" and Logs "on"

  Scenario Outline: each switch says in one line what is lost
    When I open the section "Incognito"
    Then the switch "<switch>" is on
    And the switch "<switch>" is explained by "<explanation>"

    Examples:
      | switch    | explanation                                                       |
      | Audit log | Tool calls are not recorded in the audit journal.                 |
      | History   | The conversation is kept in memory only and lost when incognito ends. |
      | Logs      | Nothing is written to the application log.                        |

  Scenario: the section says that a change applies from the next activation
    When I open the section "Incognito"
    Then the note "A change applies the next time incognito is turned on." is shown

  Scenario: the switches save
    When I open the section "Incognito"
    And I turn off the switch "History"
    Then the incognito settings are saved with Audit log "on", History "off" and Logs "on"
    And the switch "History" is off
