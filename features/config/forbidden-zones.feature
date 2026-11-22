# language: en
Feature: Zones forbidden to the files module
  The application's configuration, plugins, database and journal are
  protected zones, hard-coded in the core: the files module never reaches
  them, even when the user has allowed a folder that contains them. Relative
  paths, ".." and symbolic links are resolved before the check.

  Background:
    Given a folder allowed by the user that contains the application's folders

  @E5-3
  Scenario Outline: the zone "<zone>" stays out of reach through <form>
    When the files module targets the zone "<zone>" through <form>
    Then access is denied for reading and writing, because the zone is protected

    Examples:
      | zone          | form             |
      | configuration | an absolute path |
      | configuration | a relative path  |
      | configuration | a symbolic link  |
      | plugins       | an absolute path |
      | plugins       | a relative path  |
      | plugins       | a symbolic link  |
      | database      | an absolute path |
      | database      | a relative path  |
      | database      | a symbolic link  |
      | journal       | an absolute path |
      | journal       | a relative path  |
      | journal       | a symbolic link  |

    @E16-2
    Examples: the knowledge index and the embedding models
      | zone            | form             |
      | knowledge index | an absolute path |
      | knowledge index | a relative path  |
      | knowledge index | a symbolic link  |
      | models          | an absolute path |
      | models          | a relative path  |
      | models          | a symbolic link  |

  @E5-3
  Scenario Outline: an ordinary document of the allowed folder stays reachable through <form>
    When the files module targets an ordinary document through <form>
    Then access is granted for reading and writing

    Examples:
      | form             |
      | an absolute path |
      | a relative path  |
      | a symbolic link  |
