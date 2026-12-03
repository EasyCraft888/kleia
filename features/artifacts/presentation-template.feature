# language: en
@F7-10
Feature: A default presentation template in the settings
  The user may choose one of their own .pptx or .potx files as the default
  template of the presentations Kleia makes, in Settings › Allowed folders,
  next to the artifacts folder. It must lie inside one of the allowed
  folders and be a presentation, or the settings refuse it and keep what
  they held. The setting is the presentation_template key of the
  configuration file. While it is set and the file exists, code.run tells
  the model the template's path, to give in the inputs of a run that makes
  a presentation unless the user names another; once the file is gone,
  code.run says it is missing and to use python-pptx's default; unset,
  code.run says nothing of it. The template reaches the code only as an
  input of code.run, read like any other: a template the user downloaded
  makes the conversation one that has read external content (ADR 0088,
  "The Office kinds").

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a template inside an allowed folder is saved, and code.run gives the model its path
    Given the user keeps the template "brand.potx" in the folder "Projects"
    When the user chooses "Projects/brand.potx" as the presentation template in the settings
    Then the settings accept the presentation template
    And the configuration file holds "Projects/brand.potx" as the presentation template
    And code.run tells the model that "Projects/brand.potx" is the user's default presentation template, to give in its inputs

  Scenario: a template outside the allowed folders is refused, and the setting is unchanged
    Given the user keeps the template "brand.potx" in the folder "Projects"
    And the user chose "Projects/brand.potx" as the presentation template
    And the user keeps the template "other.potx" in the folder "outside"
    When the user chooses "outside/other.potx" as the presentation template in the settings
    Then the settings refuse the presentation template with the error code "settings.template_outside_folders" naming "outside/other.potx"
    And the configuration file holds "Projects/brand.potx" as the presentation template

  Scenario: a file that is not a presentation is refused
    Given the user keeps "notes.txt" with "Quarterly notes" in the folder "Projects"
    When the user chooses "Projects/notes.txt" as the presentation template in the settings
    Then the settings refuse the presentation template with the error code "settings.template_not_presentation" naming "Projects/notes.txt"
    And the configuration file holds no presentation template

  Scenario: a cleared template is no longer in the settings, and code.run says nothing of one
    Given the user keeps the template "brand.potx" in the folder "Projects"
    And the user chose "Projects/brand.potx" as the presentation template
    When the user clears the presentation template in the settings
    Then the settings accept the presentation template
    And the configuration file holds no presentation template
    And code.run tells the model nothing of a default presentation template

  Scenario: a template deleted since it was chosen is told missing, with python-pptx's default instead
    Given the user keeps the template "brand.potx" in the folder "Projects"
    And the user chose "Projects/brand.potx" as the presentation template
    And the user deleted "brand.potx" from the folder "Projects"
    When the user asks for a presentation
    Then code.run tells the model that the configured presentation template "Projects/brand.potx" is missing, and to use python-pptx's default

  Scenario: a template left outside the allowed folders is kept, and code.run says it cannot be used
    Given the user keeps the template "brand.potx" in the folder "Projects"
    And the user chose "Projects/brand.potx" as the presentation template
    When the user no longer allows the folder "Projects" in the settings
    Then the configuration file holds "Projects/brand.potx" as the presentation template
    And code.run tells the model that the configured presentation template "Projects/brand.potx" is outside the allowed folders, and to use python-pptx's default

  Scenario: a default template the user downloaded is read like any input, and contaminates the conversation
    Given the user keeps the template "Downloads/brand.potx" they downloaded, in the folder "Projects"
    And the user chose "Projects/Downloads/brand.potx" as the presentation template
    And the code saves "deck.pptx" as a deck that keeps to the template's layouts under /out
    When the model runs the code "build_deck()" on "Projects/Downloads/brand.potx" with the output "deck.pptx"
    Then the code was last given "brand.potx" under /in, the template the user downloaded
    And the conversation "chat" is treated as having read external content after the run
