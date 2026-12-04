# language: en
@E26-7
Feature: The side panel shows any file a conversation wrote
  Clicking a file opens it in the side panel, shown by what the file is:
  a text file as its text, an image or a PDF from Kleia's own file view
  (served in-process at /file-view/<token>, no network), a web page in the
  page viewer the shell opens. Any other file is opened at once in its
  default application, and the panel offers to open it again or to show
  it in its folder. A file Kleia may not read says why.

  Scenario: a text file shows its text
    Given the file "/Users/ada/Documents/notes.txt" is a text file reading "Call the bank on Monday"
    When the side panel opens "/Users/ada/Documents/notes.txt"
    Then the panel shows "Call the bank on Monday"

  Scenario: an image shows as an image served by Kleia
    Given the file "/Users/ada/Documents/chart.png" is an image Kleia serves with the token "token-image"
    When the side panel opens "/Users/ada/Documents/chart.png"
    Then the panel shows the image "chart.png" from "/file-view/token-image"

  Scenario: a PDF shows in a frame served by Kleia
    Given the file "/Users/ada/Documents/invoice.pdf" is a PDF Kleia serves with the token "token-pdf"
    When the side panel opens "/Users/ada/Documents/invoice.pdf"
    Then the panel shows a frame titled "invoice.pdf" from "/file-view/token-pdf"

  Scenario: a presentation opens in its application, and the panel offers to open it again or show it in its folder
    Given the file "/Users/ada/Documents/pitch.pptx" is a file Kleia cannot show
    When the side panel opens "/Users/ada/Documents/pitch.pptx"
    Then Kleia opens "/Users/ada/Documents/pitch.pptx" in its default application, once
    And the panel shows "pitch.pptx" and "Opened in its application"
    And the panel offers the actions "Open again" and "Show in folder"

  Scenario: a web page asks the shell to open the page viewer and shows no text
    Given the file "/Users/ada/Documents/report.html" is a web page whose source reads "<h1>Quarterly report</h1>"
    When the side panel opens "/Users/ada/Documents/report.html"
    Then the shell is asked to open the page viewer for "/Users/ada/Documents/report.html"
    And the panel does not show "<h1>Quarterly report</h1>"

  Scenario: a file Kleia may not read shows why
    Given the file "/Users/ada/Secrets/keys.txt" is refused with the code "files.outside_folders"
    When the side panel opens "/Users/ada/Secrets/keys.txt"
    Then the panel shows the error "This file is outside the folders you allowed."
