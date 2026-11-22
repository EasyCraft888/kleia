# language: en
@E17-2
Feature: Send and reload messages with attachments
  The interface registers the files the user attaches, by path (the native
  picker, a drop) or by bytes (a paste), before the message is sent: Kleia
  stores their bytes and returns their metadata (id, name, media type, size,
  kind). The message then goes with the text and the attachment ids, in the
  order the user attached them; it may have no text when it has at least
  one attachment. The agent gives each attachment to the model in that
  order: an image as an image; a kind Kleia cannot give a model yet is an
  error code, never dropped silently; an earlier attachment whose bytes are
  gone reaches the model as a placeholder, and the user is told.

  An attachment has the user's provenance (ADR 0014): the message stays the
  user's, the conversation is never marked as holding external content, and
  automatic tools stay automatic. A reopened conversation shows its
  attachments; their bytes reach the WebView only through Kleia's local
  asset handler, by id. A blob is held from its registration to the save of
  its message, so deleting a conversation never removes it in between; one
  registered and never sent is deleted when the app quits, and the startup
  sweep deletes the blobs no message references.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images

  Scenario: files picked or dropped are registered by path, in order, with their metadata
    Given the user's disk holds "notes.md" with plain text and "photo.png" with a PNG image
    When the interface registers the paths of "notes.md" and "photo.png"
    Then the interface receives, in that order, the attachments:
      | name      | kind  | media type                |
      | notes.md  | text  | text/plain; charset=utf-8 |
      | photo.png | image | image/png                 |
    And each attachment has the size of its file and the SHA-256 of its bytes as id

  Scenario Outline: a path that is not a readable file is refused with a code (<what>)
    Given the user's disk holds <what>
    When the interface registers the path of "<name>"
    Then the registration is refused with the code "<code>" and the parameters:
      | name | <name> |
    And no attachment is stored

    Examples:
      | what                 | name     | code                    |
      | the folder "Reports" | Reports  | attachment.is_directory |
      | no file "gone.pdf"   | gone.pdf | attachment.unreadable   |

  Scenario: a file over the size limit is refused, with its size and the limit
    Given the attachment settings allow 1 MB per file
    And the user's disk holds "big.txt" with 2 MB of text
    When the interface registers the path of "big.txt"
    Then the registration is refused with the code "attachment.too_large" and the parameters:
      | name  | big.txt |
      | size  | 2097152 |
      | limit | 1048576 |
    And no attachment is stored

  Scenario: a pasted image is registered from its bytes
    When the interface registers pasted bytes holding a PNG image, declared "image/png", without a name
    Then the interface receives, in that order, the attachments:
      | name       | kind  | media type |
      | pasted.png | image | image/png  |

  Scenario: the declared media type of pasted bytes is not trusted
    When the interface registers pasted bytes holding binary data, declared "image/png", without a name
    Then the registration is refused with the code "attachment.unsupported_type" and the parameters:
      | name      | pasted.png               |
      | mediaType | application/octet-stream |
    And no attachment is stored

  Scenario: the model receives the parts in the order the user attached them
    Given the user registered "photo.png" holding a PNG image and "holiday.jpg" holding a JPEG image
    When the user sends "Compare them" with "holiday.jpg" then "photo.png"
    Then the model receives the text "Compare them", then the image of "holiday.jpg", then the image of "photo.png"

  Scenario: a message with an attachment may have no text, and is titled after it
    Given the user registered "photo.png" holding a PNG image
    When the user sends no text with "photo.png"
    Then the model receives only the image of "photo.png"
    And the conversation list shows the title "photo.png"
    And searching the conversations for "photo" finds it

  Scenario: a message with neither text nor attachment is refused
    When the user sends no text and no attachment
    Then the send fails with the code "command.invalid_arguments"
    And nothing reaches the model

  Scenario: an attachment keeps the user's provenance and automatic tools stay automatic
    Given the side-effect tool "files.write" runs automatically by the user's rules
    And the model answers by calling "files.write"
    And the user registered "photo.png" holding a PNG image
    When the user sends "Save a copy" with "photo.png"
    Then the message holding "photo.png" has the user's origin
    And the conversation is never marked as holding external content
    And "files.write" ran without asking the user

  Scenario: a reopened conversation shows its attachments
    Given the user registered "photo.png" holding a PNG image
    And the user sent "Look" with "photo.png"
    When Kleia restarts and the interface opens the conversation
    Then the user's turn "Look" shows the attachment "photo.png" of kind "image", media type "image/png", with its size and id
    And the interface shows the conversation as not tainted

  Scenario: the bytes of an image reach the WebView through the asset handler, by id
    Given the user registered "photo.png" holding a PNG image
    When the WebView requests the attachment "photo.png" by its id
    Then the asset handler answers the bytes of the PNG image as "image/png"
    And the answer is inline, named "photo.png", and never sniffed

  Scenario: a document served to the WebView is confined
    Given the user registered "report.pdf" holding a PDF document
    When the WebView requests the attachment "report.pdf" by its id
    Then the asset handler answers the bytes of the PDF document as "application/pdf"
    And the answer forbids scripts and network requests

  Scenario Outline: the asset handler serves nothing but a stored attachment id (<request>)
    Given the user registered "photo.png" holding a PNG image
    When the WebView requests <request>
    Then the asset handler answers "not found"

    Examples:
      | request                                     |
      | an attachment id that is not stored         |
      | a path out of the attachments folder        |
      | the path of the blob of "photo.png" on disk |

  Scenario: an attachment registered and never sent is deleted when the app quits
    Given the user registered "photo.png" holding a PNG image and "draft.txt" holding plain text
    And the user sent "Look" with "photo.png"
    When the app quits
    Then the blob of "draft.txt" is gone
    And the blob of "photo.png" is still stored

  Scenario: at startup, the blobs no message references are swept after a grace period
    Given the user registered "photo.png" holding a PNG image
    And the user sent "Look" with "photo.png"
    And the attachments folder holds an unreferenced blob stored 2 hours ago
    And the attachments folder holds an unreferenced blob stored 1 minute ago
    When Kleia starts again
    Then the unreferenced blob stored 2 hours ago is gone
    And the unreferenced blob stored 1 minute ago is still stored
    And the blob of "photo.png" is still stored

  Scenario: deleting a conversation never removes the bytes of a message about to be sent
    Given the user registered "photo.png" holding a PNG image
    And the user sent "Look" with "photo.png"
    And the user registered "copy.png" holding the same PNG image, for a new conversation
    When the first conversation is deleted with its attachments
    Then the blob of "photo.png" is still stored
    When the user sends "Here it is" with "copy.png" in the new conversation
    Then the model receives the text "Here it is", then the image of "copy.png"

  Scenario Outline: a kind Kleia cannot give the model yet fails with a code (<kind>)
    Given the user registered "<name>" holding <content>
    When the user sends "Summarise it" with "<name>"
    Then the send fails with the code "attachment.kind_not_supported" and the parameters:
      | kind | <kind> |
      | name | <name> |
    And nothing reaches the model
    And the saved conversation holds no message

    Examples:
      | name        | content          | kind   |
      | report.pdf  | a PDF document   | pdf    |
      | notes.md    | plain text       | text   |
      | letter.docx | a Word document  | office |
      | memo.mp3    | an MP3 recording | audio  |
      | demo.mp4    | an MP4 video     | video  |

  Scenario: an image whose bytes are no longer stored fails with a code
    Given the user registered "photo.png" holding a PNG image
    And the blob of "photo.png" is removed from the store
    When the user sends "Look" with "photo.png"
    Then the send fails with the code "attachment.not_found" and the id of "photo.png"
    And nothing reaches the model

  Scenario: an earlier image no longer stored reaches the model as a placeholder, and the user is told
    Given the user registered "photo.png" holding a PNG image
    And the user sent "Look" with "photo.png"
    And the blob of "photo.png" is removed from the store
    When the user sends "And now?" with no attachment
    Then the model receives in the earlier message the text "Look", then "[attachment: photo.png — no longer available]"
    And the interface is told with the code "attachment.missing_omitted" and the parameters:
      | names | photo.png |
    And the conversation still holds the attachment "photo.png"

  Scenario: an attachment id the interface never registered fails with a code
    When the user sends "Look" with the attachment id "0123"
    Then the send fails with the code "attachment.not_found" and the parameters:
      | id | 0123 |
    And nothing reaches the model

  Scenario: an image to a model that cannot read images is refused on its metadata
    Given the model does not read images
    And the user registered "photo.png" holding a PNG image
    When the user sends "Look" with "photo.png"
    Then the send fails with the code "attachment.unsupported_by_model" and the parameters:
      | kind  | image             |
      | model | claude-sonnet-5-5 |
    And nothing reaches the model
