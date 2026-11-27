# language: en
Feature: Project working folders
  A project lists working folders (ADR 0082). Each must lie inside one of
  the user's allowed folders and outside the application's protected
  zones; it is kept absolute and cleaned. In a conversation of the project,
  the files tools reach only those of its folders that the user still
  allows, recomputed at each call: a project only ever narrows the user's
  allowed folders, and a project without working folders does not narrow
  them. In these scenarios a path starting with "/" lies in the scenario's
  own home folder; the application's data folder is "/Work/Kleia".

  Background:
    Given the user's rules for projects are:
      | pattern | level |
      | files.* | auto  |
    And the user allows, for projects, the folders "/Work" and "/Personal"
    And the user's files for projects are:
      | path                    | content     |
      | /Work/acme/brief.md     | Acme brief  |
      | /Work/other.md          | Other work  |
      | /Personal/acme/notes.md | Acme notes  |
      | /Personal/diary.md      | Dear diary  |
    And the project "Acme" exists

  @E30-5
  Scenario: the working folders of a project are kept absolute and cleaned
    When the user sets the working folders of "Acme" to "/Work/acme/../acme/" and "/Personal/acme"
    Then the working folders of "Acme" are "/Work/acme" and "/Personal/acme"

  @E30-5
  Scenario Outline: a working folder the user does not allow is refused
    Given the project "Acme" works in the folders "/Work/acme"
    When the user sets the working folders of "Acme" to "<folder>"
    Then the project change is refused with the code "<code>"
    And the refusal names the working folder "<folder>"
    And the working folders of "Acme" are "/Work/acme"

    Examples:
      | folder          | code                       |
      | /Elsewhere/acme | project.folder_not_allowed |
      | /Work/Kleia     | project.folder_protected   |
      | acme            | project.folder_invalid     |

  @E30-5
  Scenario Outline: the files tools of a project conversation are confined to its folders
    Given the project "Acme" works in the folders "/Work/acme"
    And the user starts a conversation in the project "Acme"
    When the model reads, in the conversation, the file "<file>"
    Then the files call <outcome>

    Examples:
      | file                    | outcome                                     |
      | /Work/acme/brief.md     | returns "Acme brief"                        |
      | /Work/other.md          | is refused: outside the allowed folders     |
      | /Personal/acme/notes.md | is refused: outside the allowed folders     |

  @E30-5
  Scenario: a project folder the user no longer allows drops out at once
    Given the project "Acme" works in the folders "/Work/acme" and "/Personal/acme"
    And the user starts a conversation in the project "Acme"
    And the user no longer allows, for projects, the folder "/Personal"
    When the model searches, in the conversation, the files named "*.md"
    Then the files found are "/Work/acme/brief.md"

  @E30-5
  Scenario: a project none of whose folders is still allowed reaches no file
    Given the project "Acme" works in the folders "/Personal/acme"
    And the user starts a conversation in the project "Acme"
    And the user no longer allows, for projects, the folder "/Personal"
    When the model reads, in the conversation, the file "/Work/other.md"
    Then the files call is refused: no folder is allowed

  @E30-5
  Scenario: a project without working folders does not narrow the user's folders
    Given the user starts a conversation in the project "Acme"
    When the model searches, in the conversation, the files named "*.md"
    Then the files found are "/Personal/acme/notes.md", "/Personal/diary.md", "/Work/acme/brief.md" and "/Work/other.md"
