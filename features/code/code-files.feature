# language: en
@F11-4
Feature: Files in and out of the code tool, through the security core
  The model gives code.run files of the user to work on, and names the
  files the code writes. An input is read as files.read reads it: within
  the allowed folders, under a size cap, and a downloaded file or an
  artifact of external origin makes the conversation one that has read
  external content. The code sees copies under /in and writes under /out;
  what it writes stays in Kleia, held for the conversation under a handle,
  until the model writes it with files.create or as an artifact, through
  the same policy, confirmation and journal as any other write (ADR 0087,
  "The tool: code.run"; ADR 0088). The engine of these scenarios is a
  stand-in that writes what the scenario says.

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a file of the user goes in and a computed file comes out, held under a handle
    Given the user keeps "sales.csv" with "month,total" in the folder "Projects"
    And the code writes "summary.xlsx" with "PK summary" under /out
    When the model runs the code "summarise()" on "Projects/sales.csv" with the output "summary.xlsx"
    Then the code was given "sales.csv" under /in with "month,total"
    And the model is told the handle of "summary.xlsx" and its size of 10 bytes
    And the journal of the run keeps the input "Projects/sales.csv" and the output "summary.xlsx" of 10 bytes
    And the artifacts journal holds no "month,total"
    And the artifacts journal holds no "PK summary"

  @F11-5
  Scenario: the run's block is given the files it read and produced, never their content
    Given the user keeps "sales.csv" with "month,total" in the folder "Projects"
    And the code writes "summary.xlsx" with "PK summary" under /out
    When the model runs the code "summarise()" on "Projects/sales.csv" with the output "summary.xlsx"
    Then the block of the run lists the input "Projects/sales.csv"
    And the block of the run lists the output "summary.xlsx" of 10 bytes
    And the block of the run holds no "month,total", no "PK summary" and no handle

  Scenario: the model writes the computed file into an allowed folder with files.create
    Given the user keeps "sales.csv" with "month,total" in the folder "Projects"
    And the code writes "summary.xlsx" with "PK summary" under /out
    And the model ran the code "summarise()" on "Projects/sales.csv" with the output "summary.xlsx"
    When the model creates the file "Projects/summary.xlsx" from the output "summary.xlsx"
    Then the folder "Projects" holds "summary.xlsx" with "PK summary"

  Scenario: an input outside the allowed folders is refused as the file tools refuse it
    Given the user keeps "secret.csv" with "salaries" outside the allowed folders
    When the model runs the code "summarise()" on "outside/secret.csv"
    Then the run is refused because "the path is outside the allowed folders"
    And the code engine was given no run

  Scenario: an input over 20 MiB is refused before the code runs
    Given the user keeps "export.csv" of 21 MiB in the folder "Projects"
    When the model runs the code "summarise()" on "Projects/export.csv"
    Then the model's call fails with the code "code.input_too_large"
    And the code engine was given no run

  Scenario: outputs over 50 MiB are refused
    Given the code writes "export.xlsx" of 51 MiB under /out
    When the model runs the code "export()" with the output "export.xlsx"
    Then the model's call fails with the code "code.output_too_large"

  Scenario: a downloaded input makes the conversation one that has read external content
    Given the user keeps the downloaded file "Downloads/prices.csv" with "item,price" in the folder "Projects"
    When the model runs the code "summarise()" on "Projects/Downloads/prices.csv"
    Then the code was given "prices.csv" under /in with "item,price"
    And the conversation "chat" is treated as having read external content after the run

  Scenario: an artifact of external origin, as input, makes the conversation one that has read external content
    Given the conversation "chat-1" has read external content
    And the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat-1"
    And the model works next in the clean conversation "chat-2"
    When the model runs the code "summarise()" on "Documents/Kleia/budget.html"
    Then the conversation "chat-2" is treated as having read external content after the run

  Scenario: written as an artifact in a conversation that has read external content, the file keeps that origin
    Given the conversation "chat-1" has read external content
    And the code writes "summary.xlsx" with "PK summary" under /out
    And the model ran the code "summarise()" with the output "summary.xlsx"
    When the model creates the artifact "summary.xlsx" from the output "summary.xlsx"
    Then the artifacts folder holds "summary.xlsx" with "PK summary"
    And Kleia keeps a record of "summary.xlsx" of kind "spreadsheet", from the conversation "chat-1", with the hash of "PK summary", contaminated

  Scenario: replacing an artifact the user edited with a computed file asks first, saying it was edited outside Kleia
    Given the code writes "report.xlsx" with "PK report 1" under /out
    And the model ran the code "report()" with the output "report.xlsx"
    And the model created the artifact "report.xlsx" from the output "report.xlsx"
    And the user edited "report.xlsx" in the artifacts folder to "PK report edited"
    And the code writes "report.xlsx" with "PK report 2" under /out
    And the model ran the code "report()" with the output "report.xlsx"
    When the model replaces the artifact "report.xlsx" with the output "report.xlsx"
    Then the user is asked to confirm the change of "report.xlsx", because it was edited outside Kleia
    And the artifacts folder holds "report.xlsx" with "PK report 2"

  Scenario: a computed file cannot become an artifact of another kind
    Given the code writes "summary.xlsx" with "PK summary" under /out
    And the model ran the code "summarise()" with the output "summary.xlsx"
    When the model creates the artifact "summary.docx" from the output "summary.xlsx"
    Then the model's call fails with the code "artifact.unsupported_kind"
    And the artifacts folder does not hold "summary.docx"

  Scenario: an unknown handle writes nothing
    When the model creates the file "Projects/summary.xlsx" from the handle "run:unknown/summary.xlsx"
    Then the model's call fails with the code "code.staged_not_found"
    And the folder "Projects" does not hold "summary.xlsx"
