# language: en
@F7-2
Feature: The card of an artifact in the thread
  Each file the assistant makes shows in the thread as a card: its name,
  its kind, its size, the action to open it in the default application and
  the action to show it in its folder. A web page can also be viewed inside
  Kleia, in a sandboxed frame Kleia serves with no network (ADR 0088). The
  card asks whether its file is still there, and says so when it is not.

  Scenario: the card of a web page shows its name, kind and size, and its three actions
    Given the assistant made the page "report.html" of 2400 bytes, whose file is there
    Then the card shows "report.html", "Web page" and "2.4 kB"
    And the card offers the actions "View", "Open" and "Show in folder"

  Scenario: a spreadsheet has no viewer
    Given the assistant made the spreadsheet "budget.xlsx" of 5100 bytes, whose file is there
    Then the card shows "budget.xlsx", "Spreadsheet" and "5.1 kB"
    And the card offers the actions "Open" and "Show in folder", and no "View"

  Scenario: Open hands the file to the default application
    Given the assistant made the page "report.html" of 2400 bytes, whose file is there
    When the user clicks "Open" on the card
    Then Kleia opens "/Users/ada/Documents/Kleia/report.html" in the default application

  Scenario: Show in folder reveals the file in its folder
    Given the assistant made the page "report.html" of 2400 bytes, whose file is there
    When the user clicks "Show in folder" on the card
    Then Kleia shows "/Users/ada/Documents/Kleia/report.html" in its folder

  Scenario: a file that is no longer there
    Given the assistant made the page "report.html" of 2400 bytes, whose file was since deleted
    Then the card says "This file is no longer there."
    And the actions "View" and "Open" are disabled

  Scenario: the viewer runs the page in a sandboxed frame served by Kleia
    Given the assistant made the page "report.html" of 2400 bytes, whose file is there
    And Kleia gives the view token "token-1" for "/Users/ada/Documents/Kleia/report.html"
    When the user clicks "View" on the card
    Then a frame titled "report.html" shows "/artifact-view/token-1"
    And the frame is sandboxed with "allow-scripts" only, never "allow-same-origin"
    And the frame sends no referrer
