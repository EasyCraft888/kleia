# language: en
@F7-11
Feature: A confirmed change is checked again just before it runs
  What the user confirmed rests on the file as it was when the confirmation
  was asked. If the user saves the file while the confirmation waits, the
  change the model asked for no longer rests on what the user approved:
  just before it runs, the call is checked again, and if what it rests on
  changed, nothing is written. The call fails with a code the interface
  translates, the model is told to read the file again and call again, no
  second confirmation is asked in the same call, and the journal keeps the
  code. A file unchanged throughout is written as before. A window of a few
  milliseconds between this last check and the write is accepted (ADR 0005,
  ADR 0088, "Changing an artifact").

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet
    And the model created the page "budget.html" with "<h1>Budget</h1><p>Rent</p><p>Food</p>" in the conversation "chat-1"

  Scenario: a page edited outside Kleia, saved again while its confirmation waits, is not overwritten
    Given the user edited "budget.html" in the artifacts folder to "<h1>Budget</h1><p>Rent 900</p>"
    And the user approves overwriting the page
    And while the confirmation waits, the user saves "budget.html" in the artifacts folder as "<h1>Budget</h1><p>Rent 950</p>"
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the user is asked to confirm the change of "budget.html", because it was edited outside Kleia
    And the change is not made, because the page changed while the confirmation waited
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent 950</p>"
    And the artifacts folder does not hold "budget (2).html"
    And the record of "budget.html" still has the hash of "<h1>Budget</h1><p>Rent</p><p>Food</p>"
    And the journal entry of the change carries the code "command.changed_while_waiting"

  Scenario: a page unchanged when the user is asked, edited while the confirmation waits, is not overwritten
    Given the user's rules ask before every change of an artifact
    And the user approves overwriting the page
    And while the confirmation waits, the user saves "budget.html" in the artifacts folder as "<h1>Budget</h1><p>Rent 900</p>"
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the user is asked once to confirm the change of "budget.html", by the user's rule alone
    And the change is not made, because the page changed while the confirmation waited
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent 900</p>"
    And the journal entry of the change carries the code "command.changed_while_waiting"

  Scenario: a page unchanged while its confirmation waits is changed as before
    Given the user's rules ask before every change of an artifact
    And the user approves overwriting the page
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the user is asked once to confirm the change of "budget.html", by the user's rule alone
    And the artifacts folder holds "budget.html" with "<h1>Budget 2027</h1>"
    And the record of "budget.html" is still the one it was created with, now with the hash of "<h1>Budget 2027</h1>"

  Scenario: a page changed without a confirmation is changed as before
    When the model rewrites the page "budget.html" with "<h1>Budget 2027</h1>"
    Then the page is changed without asking the user
    And the artifacts folder holds "budget.html" with "<h1>Budget 2027</h1>"

  Scenario: a change that leaves script, confirmed in a contaminated conversation, is not made if the page is saved while it waits
    Given the conversation "chat-1" has read external content
    And the user approves overwriting the page
    And while the confirmation waits, the user saves "budget.html" in the artifacts folder as "<h1>Budget</h1><p>Rent 900</p><p>Food</p>"
    When the model changes the page "budget.html", replacing "<p>Food</p>" with '<button onclick="add()">Add</button>'
    Then the user is asked to confirm the change of "budget.html", because it has script and the conversation is contaminated
    And the change is not made, because the page changed while the confirmation waited
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1><p>Rent 900</p><p>Food</p>"
