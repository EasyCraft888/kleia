# language: en
@E29-5
Feature: Approving a calendar change
  A change to the user's calendar asks every time. The dialog says in one
  plain sentence what the change does: the whole series of a recurring
  event, one occurrence only, or a single event. It shows the event as
  Kleia read it before asking, its start and its calendar, and warns that
  the attendees may be notified.

  Scenario: deleting a whole series says so plainly
    Given a pending "calendar.delete" of the recurring event "Weekly sync" in "Work", applied to the "series"
    Then the dialog is titled "Delete an event of your calendar"
    And the calendar change reads "This deletes the whole series of “Weekly sync”: every occurrence, not only one."
    And the calendar change shows the calendar "Work"
    And the approve button reads "Approve and delete"

  Scenario: changing one occurrence says the rest of the series stays
    Given a pending "calendar.update" of the recurring event "Weekly sync" in "Work", applied to the "occurrence"
    Then the calendar change reads "This changes only this occurrence of “Weekly sync”; the rest of the series stays as it is."

  Scenario: moving a whole series in time says it keeps its first date
    Given a pending "calendar.update" of the recurring event "Weekly sync" in "Work", applied to the "series", moved to 9am
    Then the calendar change reads "This changes the whole series of “Weekly sync”: every occurrence. The series keeps its first date; only its time of day and its length change."

  Scenario: a new all-day event goes to the default calendar
    Given a pending "calendar.create" of the all-day event "Offsite" on 2026-12-02
    Then the dialog is titled "Add an event to your calendar"
    And the calendar change reads "This adds “Offsite” to your calendar."
    And the calendar change starts "Wednesday, December 2, 2026"
    And the calendar change shows the calendar "The account’s default calendar"

  Scenario: the calendar change is translated
    Given a pending "calendar.delete" of the recurring event "Weekly sync" in "Work", applied to the "series", shown in "fr"
    Then the dialog is titled "Supprimer un événement de votre agenda"
    And the calendar change reads "Ceci supprime toute la série « Weekly sync » : chaque occurrence, pas seulement une."
