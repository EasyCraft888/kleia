# language: en
@E25-5
Feature: Kleia's memory as a source of the knowledge index
  A scope can include "Memory": every memory Kleia saved, with no reference
  and no rule (ADR 0064, ADR 0066). Each memory is indexed as its text,
  dated by when it was saved, so knowledge.search finds a memory by its
  meaning, where memory.search only matches its words.

  The index follows the memory. A memory the model saves asks for a pass at
  once, without waiting for the periodic one; a memory the user deletes
  from the memory list leaves the index at once, before any pass. A memory
  is never edited: saving the same text again keeps a single memory.

  No memory is saved during an incognito conversation (ADR 0066, which
  supersedes ADR 0036 § Memory): memory.save stays offered but fails with
  the code memory.incognito, and neither the memory list nor the index
  receives anything.

  Background:
    Given Kleia's memories are saved at "2026-11-26T09:30:00Z"
    And Kleia indexes its memory in the background, with a periodic pass every hour

  Scenario: a memory the model saves is found by its meaning
    Given the scope "Default" includes the memory
    And the memory "Paul is the head of the finance team" is indexed
    When the model saves the memory "Claire prefers the committee meetings on Monday" during a conversation
    Then a knowledge search for "which day suits Claire for the committee" finds first the memory "Claire prefers the committee meetings on Monday"

  Scenario: the user adds the memory to a scope, and the memories saved before are indexed
    Given the memory "Claire prefers the committee meetings on Monday" was saved while no scope included the memory
    When the user adds the memory to the scope "Default" in the settings
    Then the section lists the memory in the scope "Default", with no reference and no rule
    And a knowledge search for "which day suits Claire for the committee" finds first the memory "Claire prefers the committee meetings on Monday"

  Scenario: a memory the user deletes leaves the index at once
    Given the scope "Default" includes the memory
    And the memory "Claire prefers the committee meetings on Monday" is indexed
    When the user deletes the memory "Claire prefers the committee meetings on Monday" in the memory settings
    Then the index holds nothing of the memory "Claire prefers the committee meetings on Monday", without waiting for a pass

  Scenario: no memory is saved during an incognito conversation
    Given the scope "Default" includes the memory
    And the user is in an incognito conversation
    When the model saves the memory "Claire now lives in Lyon" during a conversation
    Then the tool block of the save shows the error code "memory.incognito"
    And the memory list in the settings is empty
    And after a pass, the index holds no memory
