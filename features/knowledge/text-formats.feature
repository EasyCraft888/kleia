# language: en
@E25-7
Feature: Plain-text formats in indexed folders
  Besides text and Markdown, the indexer reads the other plain-text
  formats of the chosen folders: documentation markup, data and
  configuration files, source code. They need no extraction: a file is
  indexed as it is, so long as it is UTF-8 text. HTML pages and files that
  usually hold secrets (.env) are not indexed.

  The scenarios run the real index and fsguard, with the deterministic fake
  embedder.

  Background:
    Given the folder "Work" holds the files:
      | file               | content                                       |
      | guide.rst          | Install guide\n\nRun the installer twice.     |
      | budget.csv         | item,amount\nservers,1200\nlicences,300       |
      | config.yaml        | retention: 30 days                            |
      | events.json        | {"event": "kickoff", "city": "Nantes"}        |
      | src/main.go        | package main\n\nfunc main() { greet() }       |
      | scripts/backup.py  | def backup():\n    copy_archive()             |
      | page.html          | <html><body>A saved page</body></html>        |
      | .env               | API_KEY=secret                                |
      | photo.png          | not text                                      |
    And the user chose the source "Work"

  Scenario: the plain-text formats of a folder are indexed
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Work/budget.csv        |
      | Work/config.yaml       |
      | Work/events.json       |
      | Work/guide.rst         |
      | Work/scripts/backup.py |
      | Work/src/main.go       |
    And the indexer reports 6 files, 6 up to date, idle

  Scenario: the content of a configuration file is searchable
    When the indexer makes a pass
    Then a search of the index for "retention" finds "retention: 30 days" in "Work/config.yaml"

  Scenario: a file with a text extension that is not text is skipped, the pass goes on
    Given the file "Work/export.csv" holds bytes that are not UTF-8
    When the indexer makes a pass
    Then the index holds exactly the files:
      | Work/budget.csv        |
      | Work/config.yaml       |
      | Work/events.json       |
      | Work/guide.rst         |
      | Work/scripts/backup.py |
      | Work/src/main.go       |
    And the indexer reports 7 files, 7 up to date, idle
