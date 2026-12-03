# language: en
@F11-6
Feature: The outputs of code runs share one budget
  The files code runs produce stay in Kleia, held under a handle, until the
  model writes them. All conversations together keep at most a budget of
  bytes of them (200 MiB in the app). When a new output would go over it,
  the oldest outputs, of any conversation, are dropped first until it fits.
  A dropped output answers that it is no longer kept, which is not the same
  as a handle Kleia never gave (ADR 0087). In these scenarios the budget is
  2 MiB; the engine is a stand-in that writes what the scenario says.

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet
    And the outputs of code runs are kept up to 2 MiB in total

  Scenario: past the budget, the oldest output is dropped, whatever its conversation
    Given the model works next in the clean conversation "chat-1"
    And the code writes "january.xlsx" of 1 MiB under /out
    And the model ran the code "january()" with the output "january.xlsx"
    And the model works next in the clean conversation "chat-2"
    And the code writes "february.xlsx" of 1 MiB under /out
    And the model ran the code "february()" with the output "february.xlsx"
    And the code writes "march.xlsx" of 1 MiB under /out
    When the model runs the code "march()" with the output "march.xlsx"
    Then the output "january.xlsx" is no longer kept
    And the output "february.xlsx" is still kept
    And the output "march.xlsx" is still kept

  Scenario: an artifact cannot be created from a dropped output, and the model is told to run the code again
    Given the code writes "summary.xlsx" with "PK summary" under /out
    And the model ran the code "summarise()" with the output "summary.xlsx"
    And the code writes "filler-1.xlsx" of 1 MiB under /out
    And the model ran the code "fill(1)" with the output "filler-1.xlsx"
    And the code writes "filler-2.xlsx" of 1 MiB under /out
    And the model ran the code "fill(2)" with the output "filler-2.xlsx"
    When the model creates the artifact "summary.xlsx" from the output "summary.xlsx"
    Then the model's call fails with the code "files.staged_expired"
    And the model is told the file is no longer kept and to run the code again
    And the artifacts folder does not hold "summary.xlsx"

  Scenario: an artifact cannot be replaced by a dropped output
    Given the code writes "report.xlsx" with "PK report 1" under /out
    And the model ran the code "report()" with the output "report.xlsx"
    And the model created the artifact "report.xlsx" from the output "report.xlsx"
    And the code writes "report.xlsx" with "PK report 2" under /out
    And the model ran the code "report()" with the output "report.xlsx"
    And the code writes "filler-1.xlsx" of 1 MiB under /out
    And the model ran the code "fill(1)" with the output "filler-1.xlsx"
    And the code writes "filler-2.xlsx" of 1 MiB under /out
    And the model ran the code "fill(2)" with the output "filler-2.xlsx"
    When the model replaces the artifact "report.xlsx" with the output "report.xlsx"
    Then the model's call fails with the code "files.staged_expired"
    And the artifacts folder holds "report.xlsx" with "PK report 1"

  Scenario: a handle Kleia never gave is still not found once outputs were dropped
    Given the code writes "summary.xlsx" with "PK summary" under /out
    And the model ran the code "summarise()" with the output "summary.xlsx"
    And the code writes "filler-1.xlsx" of 1 MiB under /out
    And the model ran the code "fill(1)" with the output "filler-1.xlsx"
    And the code writes "filler-2.xlsx" of 1 MiB under /out
    And the model ran the code "fill(2)" with the output "filler-2.xlsx"
    When the model creates the artifact "summary.xlsx" from the handle "run:unknown/summary.xlsx"
    Then the model's call fails with the code "code.staged_not_found"
    And the artifacts folder does not hold "summary.xlsx"
