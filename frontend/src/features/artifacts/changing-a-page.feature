# language: en
@F7-4
Feature: A changed page stays one artifact in the thread
  The thread keeps one artifact, not one per change: the assistant's change
  of a page shows as a compact line naming the page, with View for a page,
  and the page's card follows the file. Kleia says when it writes an
  artifact's file; a viewer open on that page loads it again (ADR 0088,
  "Changing an artifact").

  Scenario: the change of a page is a compact line, not a second card
    Given the assistant changed the page "report.html" of 3100 bytes
    Then the thread shows "report.html changed"
    And the line offers "View", and neither "Open" nor "Show in folder"
    And the line shows neither the kind "Web page" nor the size "3.1 kB"

  Scenario: the card of the page shows its new size once its file changes
    Given the assistant made the page "report.html" of 2400 bytes, whose file is there
    When Kleia writes "/Users/ada/Documents/Kleia/report.html" again, now 3100 bytes
    Then the card shows "3.1 kB"

  Scenario: an open viewer loads the page again when its file changes
    Given the user is viewing the page "report.html" through the view token "token-1"
    When Kleia writes "/Users/ada/Documents/Kleia/report.html" again, now 3100 bytes
    Then the frame titled "report.html" loads the page again

  Scenario: an open viewer is left alone when another page changes
    Given the user is viewing the page "report.html" through the view token "token-1"
    When Kleia writes "/Users/ada/Documents/Kleia/plan.html" again, now 900 bytes
    Then the frame titled "report.html" still shows "/artifact-view/token-1", not loaded again
