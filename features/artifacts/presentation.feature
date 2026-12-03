# language: en
@F7-9
Feature: A PowerPoint presentation artifact
  The user asks for a presentation. The model writes it with code.run and
  python-pptx, on the layouts of the user's template or of python-pptx's
  default one, under /out, then makes it an artifact with artifact.create
  from the handle of the run: the .pptx lands in the artifacts folder as the
  code wrote it, Kleia keeps its record of kind presentation, and its card
  opens it in the user's application, with no viewer in Kleia. Kleia checks
  the deck before writing it: every shape of a slide fills a placeholder of
  its layout, where the layout puts it, and its text is never shrunk to fit
  nor longer than its placeholder holds; a deck that breaks one of these
  rules is refused, nothing is written, and the model is told which slide
  to split or lay out again. To change it, the model runs code on the
  artifact and replaces it with artifact.update from the new handle: the
  same file, the same record. A deck the user edited since is not
  overwritten without asking; a deck written after reading external
  content, a downloaded template included, keeps that origin (ADR 0088,
  "The Office kinds"). The engine of these scenarios is a stand-in that
  writes under /out a deck python-pptx 1.0.2 saved, the one the scenario
  describes.

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a deck on the template's layouts becomes an artifact of kind presentation, with no viewer
    Given the code saves "deck.pptx" as a deck that keeps to the template's layouts under /out
    And the model ran the code "build_deck()" with the output "deck.pptx"
    When the model creates the artifact "deck.pptx" from the output "deck.pptx"
    Then the artifacts folder holds "deck.pptx", the deck that keeps to the template's layouts, as the code wrote it
    And Kleia keeps a record of "deck.pptx" of kind "presentation", from the conversation "chat", with the hash of the deck that keeps to the template's layouts, not contaminated
    And the card of the call names "deck.pptx" of kind "presentation" and the size of the deck that keeps to the template's layouts, with the id of its record
    And the user can open "deck.pptx" from its card, but not view it in Kleia

  Scenario Outline: a deck that leaves the layouts or does not fit them is refused, and nothing is written
    Given the code saves "deck.pptx" as a deck that <fault> under /out
    And the model ran the code "build_deck()" with the output "deck.pptx"
    When the model creates the artifact "deck.pptx" from the output "deck.pptx"
    Then the model's call fails with the code "<code>"
    And the refusal names the slide 2 and the <part> "<name>"
    And the model is told nothing was written, and to split the slide or use another layout
    And the artifacts folder does not hold "deck.pptx"
    And Kleia keeps no record of "deck.pptx"

    Examples:
      | fault                                                    | code                             | part        | name                  |
      | adds a free text box to its second slide                 | artifact.slide_free_shape        | shape       | TextBox 2             |
      | moves the content placeholder of its second slide        | artifact.slide_moved_placeholder | placeholder | Content Placeholder 2 |
      | lets its second slide shrink the text to fit             | artifact.slide_text_shrunk       | placeholder | Content Placeholder 2 |
      | puts more text on its second slide than its layout holds | artifact.slide_text_overflow     | placeholder | Content Placeholder 2 |

  Scenario: a file named as a presentation that is not a readable deck is refused
    Given the code writes "deck.pptx" with "PK not a deck" under /out
    And the model ran the code "build_deck()" with the output "deck.pptx"
    When the model creates the artifact "deck.pptx" from the output "deck.pptx"
    Then the model's call fails with the code "artifact.deck_unreadable"
    And the refusal names the file "deck.pptx"
    And the artifacts folder does not hold "deck.pptx"

  Scenario: the model changes the deck from a run on it, in the same file and the same record
    Given the model made the deck "deck.pptx" that keeps to the template's layouts
    And the code saves "deck.pptx" as a deck that keeps to the template's layouts, with a slide of next steps under /out
    And the model ran the code "add_next_steps()" on "Documents/Kleia/deck.pptx" with the output "deck.pptx"
    When the model replaces the artifact "deck.pptx" with the output "deck.pptx"
    Then the code was last given "deck.pptx" under /in, the deck that keeps to the template's layouts
    And the presentation is changed without asking the user
    And the artifacts folder holds "deck.pptx", the deck that keeps to the template's layouts, with a slide of next steps, as the code wrote it
    And the record of "deck.pptx" is still the one it was made with, now with the hash of the deck that keeps to the template's layouts, with a slide of next steps

  Scenario: replacing a deck the user edited asks first, saying it was edited outside Kleia
    Given the model made the deck "deck.pptx" that keeps to the template's layouts
    And the user edited "deck.pptx" in the artifacts folder into the deck that the user retitled by hand
    And the code saves "deck.pptx" as a deck that keeps to the template's layouts, with a slide of next steps under /out
    And the model ran the code "add_next_steps()" on "Documents/Kleia/deck.pptx" with the output "deck.pptx"
    When the model replaces the artifact "deck.pptx" with the output "deck.pptx"
    Then the user is asked to confirm the change of "deck.pptx", because it was edited outside Kleia
    And the artifacts folder holds "deck.pptx", the deck that keeps to the template's layouts, with a slide of next steps, as the code wrote it

  Scenario: a deck written after reading external content keeps that origin
    Given the conversation "chat-1" has read external content
    And the code saves "deck.pptx" as a deck that keeps to the template's layouts under /out
    And the model ran the code "build_deck()" with the output "deck.pptx"
    When the model creates the artifact "deck.pptx" from the output "deck.pptx"
    Then Kleia keeps a record of "deck.pptx" of kind "presentation", from the conversation "chat-1", with the hash of the deck that keeps to the template's layouts, contaminated

  Scenario: a deck built on a template the user downloaded keeps that origin
    Given the user keeps the template "Downloads/brand.potx" they downloaded, in the folder "Projects"
    And the code saves "deck.pptx" as a deck that keeps to the template's layouts under /out
    And the model ran the code "build_deck()" on "Projects/Downloads/brand.potx" with the output "deck.pptx"
    When the model creates the artifact "deck.pptx" from the output "deck.pptx"
    Then the code was last given "brand.potx" under /in, the template the user downloaded
    And Kleia keeps a record of "deck.pptx" of kind "presentation", from the conversation "chat", with the hash of the deck that keeps to the template's layouts, contaminated
