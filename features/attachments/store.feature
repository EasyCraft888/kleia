# language: en
@E17-1
Feature: Attachment model and store
  A file the user attaches to a message is copied into Kleia's attachments
  folder, under the SHA-256 of its bytes: the same bytes are stored once,
  and the original file can move or change without touching the
  conversation. The message keeps an attachment part, metadata only: its
  id, the original file name, the media type, the size and a kind (image,
  text, pdf, office, audio, video). The media type is detected from the
  content, never from the file name.

  The attachments folder is a protected zone: the files module never reads
  nor writes it. Deleting a conversation deletes the blobs no other message
  references. The limits per file, per message (count) and per message
  (total size) are settings with defaults; going over one is an error code
  with its parameters.

  An attachment has the user's provenance (ADR 0030): it never taints the
  conversation.

  Background:
    Given Kleia's folders are in a fresh application folder

  Scenario: the same bytes attached twice are stored once, under their SHA-256
    When the user attaches "report.pdf" holding a PDF document
    And the user attaches "report-copy.pdf" holding the same PDF document
    Then both attachments have for id the SHA-256 of the PDF document
    And Kleia's attachments folder holds 1 blob

  Scenario Outline: the media type of "<name>" comes from its content, not from its name
    When the user attaches "<name>" holding <content>
    Then the attachment "<name>" is of kind "<kind>" with the media type "<media type>"

    Examples:
      | name        | content                      | kind   | media type                                                                  |
      | photo.png   | a PNG image                  | image  | image/png                                                                   |
      | holiday.png | a JPEG image                 | image  | image/jpeg                                                                  |
      | banner.webp | a WebP image                 | image  | image/webp                                                                  |
      | report.pdf  | plain text                   | text   | text/plain; charset=utf-8                                                   |
      | main.go     | Go source code               | text   | text/plain; charset=utf-8                                                   |
      | scan        | a PDF document               | pdf    | application/pdf                                                             |
      | letter.docx | a Word document              | office | application/vnd.openxmlformats-officedocument.wordprocessingml.document     |
      | budget.xlsx | an Excel workbook            | office | application/vnd.openxmlformats-officedocument.spreadsheetml.sheet           |
      | slides.pptx | a PowerPoint presentation    | office | application/vnd.openxmlformats-officedocument.presentationml.presentation   |
      | minutes.odt | an OpenDocument text         | office | application/vnd.oasis.opendocument.text                                     |
      | memo.mp3    | an MP3 recording             | audio  | audio/mpeg                                                                  |
      | memo.m4a    | an M4A recording             | audio  | audio/mp4                                                                   |
      | demo.mp4    | an MP4 video                 | video  | video/mp4                                                                   |

  Scenario Outline: a file Kleia cannot read is refused and nothing is stored (<content>)
    When the user attaches "<name>" holding <content>
    Then the attachment is refused with the code "attachment.unsupported_type" and the parameters:
      | name      | <name>       |
      | mediaType | <media type> |
    And Kleia's attachments folder holds 0 blobs

    Examples:
      | name        | content             | media type      |
      | letter.docx | a plain zip archive | application/zip |

  Scenario: binary content is refused and nothing is stored
    When the user attaches "notes.txt" holding binary data
    Then the attachment is refused with the code "attachment.binary" and the parameters:
      | name | notes.txt |
    And Kleia's attachments folder holds 0 blobs

  Scenario: the message keeps the metadata of its attachment, the bytes stay in the store
    Given the user attached "report.pdf" holding a PDF document to a message of the conversation "Q3"
    When Kleia restarts and reopens the conversation "Q3"
    Then its message holds the attachment "report.pdf" of kind "pdf", with its size and the SHA-256 of the PDF document as id
    And the database does not hold the bytes of the PDF document
    And the store returns the bytes of the PDF document for that id
    And the conversation "Q3" is not tainted

  Scenario: a message saved with an inline image before attachments still loads
    Given the database holds the conversation "old" saved with an inline PNG image, as before attachments
    When Kleia restarts and reopens the conversation "old"
    Then its message holds the inline PNG image, byte for byte

  Scenario: deleting a conversation deletes the blobs no other message references
    Given the user attached "shared.pdf" holding a PDF document to a message of the conversation "A"
    And the user attached "photo.png" holding a PNG image to a message of the conversation "A"
    And the user attached "shared-copy.pdf" holding the same PDF document to a message of the conversation "B"
    When the user deletes the conversation "A"
    Then the conversation "A" no longer exists
    And the blob of the PNG image is deleted
    And the blob of the PDF document is kept
    When the user deletes the conversation "B"
    Then the blob of the PDF document is deleted
    And Kleia's attachments folder holds 0 blobs

  Scenario: deleting an unknown conversation is an error code
    When the user deletes the conversation "nowhere"
    Then the deletion fails with the code "conversation.not_found"

  Scenario: the limits have defaults
    Given the settings file says nothing about attachments
    Then the attachment limits are 32 MB per file, 10 files per message and 64 MB per message

  @E17-9
  Scenario: the text budget is a setting, of 200 KB by default
    Given the settings file says nothing about attachments
    Then the text budget is 200 KB
    Given the settings file sets the text budget to 64 KB
    Then the text budget is 64 KB

  @E17-11
  Scenario: the row limit of a sheet is a setting, of 1000 rows by default
    Given the settings file says nothing about attachments
    Then the row limit of a sheet is 1000 rows
    Given the settings file sets the row limit of a sheet to 50 rows
    Then the row limit of a sheet is 50 rows

  @E17-13
  Scenario: the duration limit of audio and video is a setting, of 60 minutes by default
    Given the settings file says nothing about attachments
    Then the duration limit of audio and video is 60 minutes
    Given the settings file sets the duration limit of audio and video to 15 minutes
    Then the duration limit of audio and video is 15 minutes

  Scenario: a file over the size limit per file is refused with its size and the limit
    Given the settings file limits attachments to 2 MB per file, 3 files per message and 3 MB per message
    When the user attaches a text file of 3 MB to one message
    Then the attachment is refused with the code "attachment.too_large" and the parameters:
      | name  | 1.txt   |
      | size  | 3145728 |
      | limit | 2097152 |
    And Kleia's attachments folder holds 0 blobs

  Scenario: files over the count limit are refused together, and none is stored
    Given the settings file limits attachments to 2 MB per file, 3 files per message and 3 MB per message
    When the user attaches 4 text files of 1 MB to one message
    Then the attachment is refused with the code "attachment.too_many" and the parameters:
      | count | 4 |
      | limit | 3 |
    And Kleia's attachments folder holds 0 blobs

  Scenario: files over the total size limit are refused together, and none is stored
    Given the settings file limits attachments to 2 MB per file, 3 files per message and 3 MB per message
    When the user attaches 2 text files of 2 MB to one message
    Then the attachment is refused with the code "attachment.message_too_large" and the parameters:
      | size  | 4194304 |
      | limit | 3145728 |
    And Kleia's attachments folder holds 0 blobs

  Scenario: attachments within every limit are accepted
    Given the settings file limits attachments to 2 MB per file, 3 files per message and 3 MB per message
    When the user attaches 3 text files of 1 MB to one message
    Then the message is accepted with 3 attachments
    And Kleia's attachments folder holds 3 blobs

  Scenario Outline: the files module can neither read nor write Kleia's attachments folder (<tool>)
    Given the user allowed a folder that holds Kleia's folders
    And the user attached "report.pdf" holding a PDF document
    When the model calls "<tool>" on the blob of the PDF document
    Then the model is told "the path is in a protected zone"
    And the store returns the bytes of the PDF document for that id

    Examples:
      | tool         |
      | files.read   |
      | files.create |
      | files.delete |
