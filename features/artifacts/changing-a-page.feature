# language: en
@F7-4
Feature: Changing a page, without overwriting the user's edits
  The model changes a page it made with the tool artifact.update: a passage
  given exactly and replaced, or the whole page rewritten. The same file is
  overwritten and its record follows it: one artifact, not one per change. A
  passage that is not in the page, or that is in it more than once, changes
  nothing. A page the user edited since Kleia wrote it is never overwritten
  without a confirmation that says so; the user may approve, refuse, or have
  the change written as a new page beside it. In a conversation that has read
  external content, a change that leaves script in the page is confirmed as a
  new scripted page is (ADR 0088, "Changing an artifact").

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet
    And the model created the page "budget.html" with "<h1>Budget</h1><p>Rent</p><p>Food</p>" in the conversation "chat-1"

  Scenario: replacing a passage changes the same file and keeps one record
    When the model changes the page "budget.html", replacing "Rent" with "Rent and heating"
    Then the page is changed without asking the user
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent and heating</p><p>Food</p>"
    And the record of "budget.html" is still the one it was created with, now with the hash of "<h1>Budget</h1><p>Rent and heating</p><p>Food</p>"
    And the call shows "budget.html" as changed, with the id of its record
    And the artifacts folder does not hold "budget (2).html"

  Scenario: a full rewrite, of the page named by its path, replaces its whole content
    When the model rewrites the page at the path of "budget.html" with "<h1>Budget 2027</h1>"
    Then the page is changed without asking the user
    And the artifacts folder holds "budget.html" with "<h1>Budget 2027</h1>"
    And the record of "budget.html" is still the one it was created with, now with the hash of "<h1>Budget 2027</h1>"

  Scenario: a passage that is not in the page changes nothing
    When the model changes the page "budget.html", replacing "Salaries" with "Wages"
    Then the call fails with the artifact error "artifact.passage_not_found"
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent</p><p>Food</p>"

  Scenario: a passage found more than once changes nothing, and the model is told how many times
    When the model changes the page "budget.html", replacing "<p>" with "<li>"
    Then the call fails with the artifact error "artifact.passage_ambiguous", found 2 times
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent</p><p>Food</p>"

  Scenario: a page whose file is gone cannot be changed
    Given the user deleted "budget.html" from the artifacts folder
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the call fails with the artifact error "artifact.file_missing"
    And the artifacts folder does not hold "budget.html"

  Scenario: a page the user edited asks first, saying it was changed outside Kleia
    Given the user edited "budget.html" in the artifacts folder to "<h1>Budget</h1><p>Rent 900</p>"
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the user is asked to confirm the change of "budget.html", because it was edited outside Kleia
    And the confirmation offers "yes, this time" only

  Scenario: approved, the page the user edited is overwritten
    Given the user edited "budget.html" in the artifacts folder to "<h1>Budget</h1><p>Rent 900</p>"
    And the user approves overwriting the page
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the artifacts folder holds "budget.html" with "<h1>Budget 2027</h1>"
    And the record of "budget.html" is still the one it was created with, now with the hash of "<h1>Budget 2027</h1>"

  Scenario: written beside, the change is a new page and the user's edits stay untouched
    Given the user edited "budget.html" in the artifacts folder to "<h1>Budget</h1><p>Rent 900</p>"
    And the user chooses to write a new page beside it
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the artifacts folder holds "budget (2).html" with "<h1>Budget 2027</h1>"
    And Kleia keeps a record of "budget (2).html" of kind "page", from the conversation "chat-1", with the hash of "<h1>Budget 2027</h1>", not contaminated
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent 900</p>"

  Scenario: refused, nothing is written
    Given the user edited "budget.html" in the artifacts folder to "<h1>Budget</h1><p>Rent 900</p>"
    And the user refuses the page
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the page is refused by the user and the model is told so
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent 900</p>"
    And the artifacts folder does not hold "budget (2).html"

  Scenario: a change that leaves script in the page, once the conversation has read external content, asks
    Given the conversation "chat-1" has read external content
    When the model changes the page "budget.html", replacing "<p>Food</p>" with '<button onclick="add()">Add</button>'
    Then the user is asked to confirm the change of "budget.html", because it has script and the conversation is contaminated
    And the artifacts folder holds "budget.html" with '<h1>Budget</h1><p>Rent</p><button onclick="add()">Add</button>'
