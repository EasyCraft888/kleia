# language: en
@F7-13
Feature: Artifact cards stay visible when the steps are hidden
  With "Show the answers only", the thread hides the assistant's steps: the
  code it ran, its output, its files and the other tool calls. The files it
  made are results, not steps: their card (created) or their change line
  (changed) still shows under the answer, with its actions. A creation that
  failed or was refused made no file and shows no card.

  Scenario: the card of a document made by code shows, the code does not
    Given the steps are hidden
    And in "Quarterly report", the assistant ran Python that printed "Saved report.docx"
    And then made the document "report.docx" of 18400 bytes
    When I open the conversation "Quarterly report"
    Then the answer "The report is ready." is shown
    And the thread shows one card, "report.docx", with "Open" and "Show in folder"
    And the thread shows no "code.run" block, no "Python code" and no "Saved report.docx"

  Scenario: the change line of a page shows when the steps are hidden
    Given the steps are hidden
    And in "Quarterly report", the assistant changed the page "report.html" of 3100 bytes
    When I open the conversation "Quarterly report"
    Then the thread shows "report.html changed" with "View"
    And the thread shows no "artifact.update" block

  Scenario: with the steps shown, the code block and the card both show
    Given the steps are shown
    And in "Quarterly report", the assistant ran Python that printed "Saved report.docx"
    And then made the document "report.docx" of 18400 bytes
    When I open the conversation "Quarterly report"
    Then the thread shows the "code.run" block with "Python code" and "Saved report.docx"
    And the thread shows one card, "report.docx", with "Open" and "Show in folder"

  Scenario: a failed creation shows no card when the steps are hidden
    Given the steps are hidden
    And in "Quarterly report", the assistant failed to make the document "draft.docx"
    And then made the document "report.docx" of 18400 bytes
    When I open the conversation "Quarterly report"
    Then the thread shows one card, "report.docx", with "Open" and "Show in folder"
    And the thread shows nothing of "draft.docx"

  Scenario: a refused creation shows no card when the steps are hidden
    Given the steps are hidden
    And in "Quarterly report", the creation of the document "draft.docx" was refused
    And then made the document "report.docx" of 18400 bytes
    When I open the conversation "Quarterly report"
    Then the thread shows one card, "report.docx", with "Open" and "Show in folder"
    And the thread shows nothing of "draft.docx"
