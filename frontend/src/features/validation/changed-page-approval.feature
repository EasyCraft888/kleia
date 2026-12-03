# language: en
@F7-4
Feature: Approval of a change to a page the user edited
  A page whose file no longer matches what Kleia wrote was edited outside
  Kleia: changing it would overwrite those edits. Kleia asks first, says so in
  its own words and names the file. Besides approving, which overwrites it,
  and refusing, the user can have the change written as a new page beside it,
  leaving the edited file untouched: the change is then approved with the
  argument "beside" set, an edit of the arguments the model is told about
  (ADR 0088, "Changing an artifact"; ADR 0023).

  Scenario: Kleia says the file was changed outside Kleia and names it
    Given a pending change of the page "budget.html", escalated because its file was edited outside Kleia
    Then the dialog says "This file was changed outside Kleia since the assistant wrote it. Approving overwrites those changes."
    And the dialog names the file "budget.html"

  Scenario: the user has the change written as a new page beside it
    Given a pending change of the page "budget.html", escalated because its file was edited outside Kleia
    When the user clicks "Write a new page beside it"
    Then the change is approved this time, with the model's arguments and "beside" set

