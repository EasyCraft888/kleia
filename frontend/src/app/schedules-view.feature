# language: en
@E22-2
Feature: Schedules view
  The Schedules panel opens from the sidebar, next to the tasks. A click on
  a reminder notification, the native one or its entry in the notification
  centre, opens the panel on that schedule: its line is scrolled into view,
  focused and marked current until the user clicks or presses a key in the
  panel. The notification names the schedule, never its text. A reminder
  of a schedule that no longer exists, or the notice that schedules were
  missed, opens the list without marking a line. Today is Monday November
  23, 2026, 09:00.

  Background:
    Given Kleia holds the schedules:
      | id | text          | due              | phase   |
      | s1 | Call the bank | 2026-11-23T08:30 | fired   |
      | s2 | Pay the rent  | 2026-11-23T10:00 | pending |
    And the notification centre holds the reminder of "s1"

  Scenario: the Schedules panel opens from the sidebar
    When I open "Schedules" in the sidebar
    Then the side panel "Schedules" lists "Call the bank" and "Pay the rent"
    And no line is marked current

  Scenario: clicking the native notification of a reminder opens the panel on its line
    When the native notification of the reminder of "s1" is clicked
    Then the side panel "Schedules" lists "Call the bank" and "Pay the rent"
    And the line "Call the bank" is marked current, focused and scrolled into view

  Scenario: opening a reminder from the notification centre opens the panel on its line
    When I click "Open" on the notification "Reminder" in the notification centre
    Then the side panel "Schedules" lists "Call the bank" and "Pay the rent"
    And the line "Call the bank" is marked current, focused and scrolled into view

  Scenario: the mark goes away at the next key press in the panel
    Given the native notification of the reminder of "s1" was clicked
    When I press a key in the side panel "Schedules"
    Then no line is marked current

  Scenario: a reminder of a schedule that no longer exists opens the list
    When the native notification of the reminder of "s9" is clicked
    Then the side panel "Schedules" lists "Call the bank" and "Pay the rent"
    And no line is marked current

  Scenario: the notice of missed schedules opens the list
    When the native notification of the missed schedules is clicked
    Then the side panel "Schedules" lists "Call the bank" and "Pay the rent"
    And no line is marked current
