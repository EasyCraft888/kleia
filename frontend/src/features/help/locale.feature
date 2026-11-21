# language: en
@E7-0
Feature: Help in each locale
  Components render in any shipped locale; scenarios choose theirs.

  Scenario Outline: the help panel is labelled in the active locale
    Given the help panel is rendered in "<locale>"
    Then its contents are labelled "<label>"

    Examples:
      | locale | label              |
      | en     | Help contents      |
      | fr     | Sommaire de l'aide |
