# language: en
@help-agent
Feature: The assistant reads the user guide
  The help module lets the assistant read Kleia's user guide, so it can
  explain how to use the application. The guide is embedded in the binary:
  help.list lists its pages and their sections, help.read reads a page or
  one section, help.search finds the sections matching some words, whatever
  their case and accents. The tools only read trusted content: they run on
  their own and never taint the conversation. Without a language asked by
  the model, the guide is read in the interface language; an English anchor
  reaches the same section of a translated page.

  Scenario: the model searches the guide, then reads a section
    When the model searches the user guide for "INCOGNITO switches", then reads the section "incognito#the-three-switches"
    Then every help call succeeds without asking the user
    And the help conversation is not tainted
    And the first hit of the search is "incognito#the-three-switches"
    And the model receives the section "incognito#the-three-switches" in "en", starting with "## The three switches"

  Scenario: the guide is read in the interface language
    Given the interface language is "fr"
    When the model reads the section "validation#the-three-levels" of the user guide
    Then every help call succeeds without asking the user
    And the model receives the section "validation#les-trois-niveaux" in "fr", starting with "## Les trois niveaux"

  Scenario: the model lists the pages of the guide
    When the model lists the pages of the user guide
    Then every help call succeeds without asking the user
    And the model receives every page of the table of contents, in order

  Scenario: an unknown page is an invalid argument
    When the model reads the page "nowhere" of the user guide
    Then the help call ends with "invalid_args"
    And the model is told to call "help.list"
