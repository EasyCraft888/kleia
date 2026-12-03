# language: en
@F7-7
Feature: A spreadsheet artifact, made and changed by the code tool
  The model makes a spreadsheet by writing code that saves a workbook under
  /out, then writing that output as an artifact: a .xlsx file in the
  artifacts folder, of kind spreadsheet, that the user opens in their
  spreadsheet application (no view in Kleia). To change it, the model gives
  the artifact to the code as an input, saves the changed workbook under the
  same name and replaces the artifact with it: the same file, the same
  record. A spreadsheet the user saved in their application since Kleia
  wrote it is never overwritten without a confirmation that says so, and the
  user may have the change written beside it instead; a workbook the user
  saved is of unknown origin, so the code that read it has read external
  content. Written in a conversation that has read external content, the
  spreadsheet keeps that origin (ADR 0088, "The Office kinds"; ADR 0087). The engine of these
  scenarios is a stand-in that saves the workbook the scenario says.

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a workbook the code saved becomes a spreadsheet the user opens in their application
    Given the code saves the workbook "budget.xlsx" with the sheets "Expenses, Income, Summary" under /out
    And the model ran the code "build_budget()" with the output "budget.xlsx"
    When the model creates the artifact "budget.xlsx" from the output "budget.xlsx"
    Then the artifacts folder holds the workbook "budget.xlsx" with the sheets "Expenses, Income, Summary"
    And Kleia keeps a record of "budget.xlsx" of kind "spreadsheet", from the conversation "chat", with the hash of its file, not contaminated
    And the card of the call names "budget.xlsx" of kind "spreadsheet" and the size of its file, with the id of its record

  Scenario: a change loads the spreadsheet and replaces the same file, under the same record
    Given the model made the spreadsheet "budget.xlsx" with the sheets "Expenses"
    And the code saves the workbook "budget.xlsx" with the sheets "Expenses, Forecast" under /out
    And the model ran the code "add_forecast()" on "Documents/Kleia/budget.xlsx" with the output "budget.xlsx"
    When the model replaces the artifact "budget.xlsx" with the output "budget.xlsx"
    Then the code was given "budget.xlsx" under /in as Kleia wrote it
    And the spreadsheet is changed without asking the user
    And the artifacts folder holds the workbook "budget.xlsx" with the sheets "Expenses, Forecast"
    And the call shows the spreadsheet "budget.xlsx" as changed, still under the record it was made with, now with the hash of its file
    And the artifacts folder does not hold "budget (2).xlsx"

  Scenario: a spreadsheet the user saved in their application is not overwritten without asking
    Given the model made the spreadsheet "budget.xlsx" with the sheets "Expenses"
    And the user saved "budget.xlsx" in their spreadsheet application with the sheets "Expenses, Notes"
    And the user approves overwriting the spreadsheet
    And the code saves the workbook "budget.xlsx" with the sheets "Expenses, Forecast" under /out
    And the model ran the code "add_forecast()" on "Documents/Kleia/budget.xlsx" with the output "budget.xlsx"
    When the model replaces the artifact "budget.xlsx" with the output "budget.xlsx"
    Then the user is asked to confirm the change of "budget.xlsx", because it was edited outside Kleia
    And the artifacts folder holds the workbook "budget.xlsx" with the sheets "Expenses, Forecast"

  Scenario: written beside, the change is a new spreadsheet and the user's workbook stays untouched
    Given the model made the spreadsheet "budget.xlsx" with the sheets "Expenses"
    And the user saved "budget.xlsx" in their spreadsheet application with the sheets "Expenses, Notes"
    And the user chooses to write a new spreadsheet beside it
    And the code saves the workbook "budget.xlsx" with the sheets "Expenses, Forecast" under /out
    And the model ran the code "add_forecast()" on "Documents/Kleia/budget.xlsx" with the output "budget.xlsx"
    When the model replaces the artifact "budget.xlsx" with the output "budget.xlsx"
    Then the artifacts folder holds the workbook "budget (2).xlsx" with the sheets "Expenses, Forecast"
    And Kleia keeps a record of "budget (2).xlsx" of kind "spreadsheet", from the conversation "chat", with the hash of its file, contaminated
    And the artifacts folder holds the workbook "budget.xlsx" with the sheets "Expenses, Notes"

  Scenario: written in a conversation that has read external content, the spreadsheet keeps that origin
    Given the conversation "chat-1" has read external content
    And the code saves the workbook "prices.xlsx" with the sheets "Prices" under /out
    And the model ran the code "tabulate_prices()" with the output "prices.xlsx"
    When the model creates the artifact "prices.xlsx" from the output "prices.xlsx"
    Then Kleia keeps a record of "prices.xlsx" of kind "spreadsheet", from the conversation "chat-1", with the hash of its file, contaminated

  Scenario: a workbook cannot replace a page
    Given the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat"
    And the code saves the workbook "budget.xlsx" with the sheets "Expenses" under /out
    And the model ran the code "build_budget()" with the output "budget.xlsx"
    When the model replaces the artifact "budget.html" with the output "budget.xlsx"
    Then the model's call fails with the code "artifact.unsupported_kind"
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1>"
