# language: en
@E17-3
Feature: Notice when the model cannot read earlier images
  A conversation that holds images can switch to a model that cannot read
  images: the earlier images then reach the model as their file name only,
  and the thread tells the user once, until the next message.

  Scenario: the notice is shown once, until the next message
    Given an open conversation that holds images
    When the conversation switches to "qwen3-8b", which cannot read images
    Then the thread reads "qwen3-8b can’t read images: the earlier images of this conversation reach it as their file name only."
    When I send "And now?"
    Then the notice is no longer shown

  Scenario: the notice is translated
    Given an open conversation that holds images, in "fr"
    When the conversation switches to "qwen3-8b", which cannot read images
    Then the thread reads "qwen3-8b ne sait pas lire les images : les images précédentes de cette conversation ne lui parviennent que par leur nom de fichier."
