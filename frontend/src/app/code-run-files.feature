# language: en
@F11-5
Feature: The code-run block shows its files
  As the assistant runs Python on files, its code-run block says which
  files the code read (each path, as the assistant gave it) and which files
  it produced (each name and size), noting that the produced files are kept
  for this conversation only. They have no Open or Save: to keep one, the
  assistant makes it an artifact. The files belong to the block, so "Show the
  answers only" hides them with it. A run without files shows no file
  section, and a run that produced nothing shows no empty "Out".

  Scenario: a run with one input and one output shows both, with the name and size
    Given the steps are shown
    And in "Brand deck", the assistant ran Python on "~/Documents/Brand.potx" that produced "deck.pptx" of 48000 bytes
    When I open the conversation "Brand deck"
    Then the "code.run" block shows "~/Documents/Brand.potx" under "In"
    And the block shows "deck.pptx · 48 kB" under "Out", kept for this conversation
    And the block offers no "Open" and no "Save"

  Scenario: with the steps hidden, nothing of the block shows
    Given the steps are hidden
    And in "Brand deck", the assistant ran Python on "~/Documents/Brand.potx" that produced "deck.pptx" of 48000 bytes
    When I open the conversation "Brand deck"
    Then the thread shows no "In", no "Out", no "~/Documents/Brand.potx" and no "deck.pptx"

  Scenario: a run without files shows no file section
    Given the steps are shown
    And in "Brand deck", the assistant ran Python that printed "42"
    When I open the conversation "Brand deck"
    Then the "code.run" block shows "Python code" and "42"
    And the block shows no "In" and no "Out"

  Scenario: a failed run that produced nothing shows its inputs only
    Given the steps are shown
    And in "Brand deck", the assistant ran Python on "~/Documents/Brand.potx" that failed with "ValueError: no slide layout"
    When I open the conversation "Brand deck"
    Then the "code.run" block shows "~/Documents/Brand.potx" under "In"
    And the block shows no "Out"
