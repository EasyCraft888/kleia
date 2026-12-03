# language: en
@F7-8
Feature: A Word document artifact
  The user asks for a Word document. The model writes it with code.run and
  python-docx, under /out, then makes it an artifact with artifact.create
  from the handle of the run: the .docx lands in the artifacts folder as the
  code wrote it, Kleia keeps its record of kind document, and its card opens
  it in the user's application, with no viewer in Kleia. To change it, the
  model runs code on the artifact and replaces it with artifact.update from
  the new handle: the same file, the same record. A document the user
  edited since is not overwritten without asking, and a document written in
  a conversation that has read external content keeps that origin (ADR 0088,
  "The Office kinds"). The engine of these scenarios is a stand-in that
  writes, under /out, a small valid Word document with the heading the
  scenario says.

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a document the code wrote becomes an artifact of kind document, with no viewer
    Given the code writes the document "report.docx" with the heading "Quarterly report" under /out
    And the model ran the code "write_report()" with the output "report.docx"
    When the model creates the artifact "report.docx" from the output "report.docx"
    Then the artifacts folder holds "report.docx", the document with the heading "Quarterly report", as the code wrote it
    And Kleia keeps a record of "report.docx" of kind "document", from the conversation "chat", with the hash of the document with the heading "Quarterly report", not contaminated
    And the card of the call names "report.docx" of kind "document" and the size of the document with the heading "Quarterly report", with the id of its record
    And the user can open "report.docx" from its card, but not view it in Kleia

  Scenario: the model changes the document from a run on it, in the same file and the same record
    Given the model made the document "report.docx" with the heading "Quarterly report"
    And the code writes the document "report.docx" with the heading "Quarterly report, with a summary" under /out
    And the model ran the code "add_summary()" on "Documents/Kleia/report.docx" with the output "report.docx"
    When the model replaces the artifact "report.docx" with the output "report.docx"
    Then the code was last given "report.docx" under /in, the document with the heading "Quarterly report"
    And the document is changed without asking the user
    And the artifacts folder holds "report.docx", the document with the heading "Quarterly report, with a summary", as the code wrote it
    And the record of "report.docx" is still the one it was made with, now with the hash of the document with the heading "Quarterly report, with a summary"

  Scenario: replacing a document the user edited asks first, saying it was edited outside Kleia
    Given the model made the document "report.docx" with the heading "Quarterly report"
    And the user edited "report.docx" in the artifacts folder into the document with the heading "Quarterly report, by hand"
    And the code writes the document "report.docx" with the heading "Quarterly report, with a summary" under /out
    And the model ran the code "add_summary()" on "Documents/Kleia/report.docx" with the output "report.docx"
    When the model replaces the artifact "report.docx" with the output "report.docx"
    Then the user is asked to confirm the change of "report.docx", because it was edited outside Kleia
    And the artifacts folder holds "report.docx", the document with the heading "Quarterly report, with a summary", as the code wrote it

  Scenario: a document written after reading external content keeps that origin
    Given the conversation "chat-1" has read external content
    And the code writes the document "report.docx" with the heading "Prices found online" under /out
    And the model ran the code "write_report()" with the output "report.docx"
    When the model creates the artifact "report.docx" from the output "report.docx"
    Then Kleia keeps a record of "report.docx" of kind "document", from the conversation "chat-1", with the hash of the document with the heading "Prices found online", contaminated

  Scenario: a document cannot replace a spreadsheet
    Given the code writes "budget.xlsx" with "PK budget" under /out
    And the model ran the code "write_budget()" with the output "budget.xlsx"
    And the model created the artifact "budget.xlsx" from the output "budget.xlsx"
    And the code writes the document "report.docx" with the heading "Budget" under /out
    And the model ran the code "write_report()" with the output "report.docx"
    When the model replaces the artifact "budget.xlsx" with the output "report.docx"
    Then the model's call fails with the code "artifact.unsupported_kind"
    And the artifacts folder holds "budget.xlsx" with "PK budget"
    And the artifacts folder does not hold "report.docx"
