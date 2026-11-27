# language: en
@E30-5
Feature: Project working folders
  The Folders section of a project's page lists its working folders. In the
  project's conversations the files tools reach only these folders, among
  the ones the user allows in the settings; without any, they reach every
  allowed folder. The user adds a folder with the system's folder picker
  and removes one from the list; each change is saved at once, and a
  refusal of Kleia is shown in the user's language.

  Scenario: a project without working folders says the files tools are not narrowed
    Given the project "Acme" has no working folder
    When the user opens the project "Acme"
    Then the section "Working folders" says "No working folder: the files tools reach every folder you allow in the settings."

  Scenario: a folder chosen with the picker is added to the working folders
    Given the project "Acme" works in "/Users/claire/Work/acme"
    And the user opened the project "Acme"
    When the user adds the folder "/Users/claire/Work/clients" with the picker
    Then the working folders "/Users/claire/Work/acme" and "/Users/claire/Work/clients" are saved
    And the section "Working folders" lists "/Users/claire/Work/acme" and "/Users/claire/Work/clients"

  Scenario: removing a working folder saves the list without it
    Given the project "Acme" works in "/Users/claire/Work/acme" and "/Users/claire/Work/clients"
    And the user opened the project "Acme"
    When the user removes the working folder "/Users/claire/Work/acme"
    Then the working folders "/Users/claire/Work/clients" are saved

  Scenario: a folder outside the allowed folders is refused in the user's language
    Given the project "Acme" works in "/Users/claire/Work/acme"
    And Kleia refuses the folder "/Users/claire/Elsewhere" as not allowed
    And the user opened the project "Acme"
    When the user adds the folder "/Users/claire/Elsewhere" with the picker
    Then the message "“/Users/claire/Elsewhere” is not inside a folder you allow in the settings." is shown
    And the section "Working folders" lists "/Users/claire/Work/acme"

  Scenario: a saved folder no longer inside the allowed folders is marked, so the user removes it
    Given the project "Acme" works in "/Users/claire/Work/acme" and "/Users/claire/Old"
    And "/Users/claire/Old" is no longer inside the folders the user allows
    When the user opens the project "Acme"
    Then the working folder "/Users/claire/Old" is marked "No longer allowed: remove it"
    And the working folder "/Users/claire/Work/acme" is not marked

  Scenario: while the folder picker is open, a second one cannot be opened
    Given the project "Acme" has no working folder
    And the user opened the project "Acme"
    When the user clicks "Add a folder…" and the picker stays open
    Then the button "Add a folder…" is disabled
    When the user cancels the picker
    Then the button "Add a folder…" is enabled again
