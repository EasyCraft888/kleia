# language: en
@E25-3
Feature: Kleia notes as a source of the knowledge index
  A scope can include "Notes": every note of Kleia, with no reference and
  no rule (ADR 0064, ADR 0066). Each note is indexed as its title and its
  body, so knowledge.search finds a note by meaning.

  The index follows the notes. A note created or edited through Kleia asks
  for a pass at once, without waiting for the periodic one; a note deleted
  through Kleia leaves the index at once, before any pass. A note edited by
  hand in its file is seen by the next periodic pass.

  Background:
    Given the scope "Default" includes the notes
    And Kleia indexes in the background, with a periodic pass every hour

  Scenario: a note created through Kleia is found by meaning
    Given the note "Groceries" reading "Buy milk, eggs and bread." is indexed
    When the user creates the note "Call the notary" reading "Ask about the deed of the house before the sale."
    Then a knowledge search for "who handles the deed of my house" finds first the note "Call the notary", its passage reading "Ask about the deed of the house before the sale."

  Scenario: an updated note is indexed again
    Given the note "Call the notary" reading "Ask about the deed of the house." is indexed
    When the user replaces the body of the note "Call the notary" with "Book the moving van for Saturday."
    Then a knowledge search for "moving van" finds first the note "Call the notary", its passage reading "Book the moving van for Saturday."
    And no passage of the note "Call the notary" reads "Ask about the deed of the house."

  Scenario: a deleted note leaves the index at once
    Given the note "Call the notary" reading "Ask about the deed of the house." is indexed
    When the user deletes the note "Call the notary"
    Then the index holds nothing of the note "Call the notary", without waiting for a pass

  Scenario: a note edited by hand is seen by the next periodic pass
    Given the note "Call the notary" reading "Ask about the deed of the house." is indexed
    And the user replaces "the deed of the house" with "the keys of the garage" by hand in the file of the note "Call the notary"
    When the periodic pass runs
    Then a knowledge search for "keys of the garage" finds first the note "Call the notary", its passage reading "Ask about the keys of the garage."
