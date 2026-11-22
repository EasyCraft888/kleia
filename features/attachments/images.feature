# language: en
@E17-8
Feature: Images sent to the model
  An attached image reaches a vision model in a form every provider takes.
  Kleia decodes PNG, JPEG, WebP and GIF (its first frame); a HEIC or HEIF
  photo is converted to JPEG when it is attached, where the platform has a
  converter (sips on macOS), and refused elsewhere. Before each request the
  agent prepares every image: downscaled to the provider's long side and
  byte limits with its aspect ratio kept, its EXIF orientation applied, then
  always re-encoded, so no metadata (location, device) reaches the model;
  the stored original is never changed. Each image follows its file name,
  as text, so the model can refer to it, in the order the user attached
  them. Anthropic receives an image block, an OpenAI-compatible provider a
  data: URL. A new message whose images alone break the model's limits per
  request (count, or bytes once prepared) is refused; otherwise the oldest
  earlier images over them are left out of the request, as a placeholder
  naming them, and the user is told. An image of more pixels than Kleia
  decodes is refused from its header when it is attached.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images

  Scenario Outline: a <format> image is accepted and reaches the model, re-encoded as <sent>
    Given the user registered "<name>" holding <content>
    When the user sends "Look" with "<name>"
    Then the model receives, in order:
      | text  | Look            |
      | text  | [image: <name>] |
      | image | <name>          |
    And the image of "<name>" reaches the model as "<sent>", of <width>×<height> pixels

    Examples:
      | format | name         | content                         | sent       | width | height |
      | PNG    | photo.png    | a PNG image of 40×30 pixels     | image/png  | 40    | 30     |
      | JPEG   | holiday.jpg  | a JPEG photo of 64×48 pixels    | image/jpeg | 64    | 48     |
      | WebP   | sticker.webp | a WebP image                    | image/png  | 1     | 1      |
      | WebP   | photo.webp   | an opaque lossy WebP photo      | image/jpeg | 150   | 100    |
      | GIF    | party.gif    | an animated GIF of 16×16 pixels | image/png  | 16    | 16     |

  Scenario: an animated GIF reaches the model as its first frame
    Given the user registered "party.gif" holding an animated GIF whose first frame is red and second blue
    When the user sends "Look" with "party.gif"
    Then the image of "party.gif" that reaches the model is red

  Scenario: a HEIC photo is converted to JPEG when it is attached, where the platform converts it
    Given the platform converts HEIC photos to JPEG
    And the user's disk holds "IMG_0042.HEIC" with a HEIC photo and "notes.md" with plain text
    When the interface registers the paths of "IMG_0042.HEIC" and "notes.md"
    Then the interface receives, in that order, the attachments:
      | name         | kind  | media type                |
      | IMG_0042.jpg | image | image/jpeg                |
      | notes.md     | text  | text/plain; charset=utf-8 |
    And the blob of "IMG_0042.jpg" holds the converted JPEG
    When the user sends "Look" with "IMG_0042.jpg"
    Then the model receives, in order:
      | text  | Look                  |
      | text  | [image: IMG_0042.jpg] |
      | image | IMG_0042.jpg          |

  Scenario: a HEIC photo is refused where the platform cannot convert it
    Given the platform cannot convert HEIC photos
    And the user's disk holds the image "IMG_0042.HEIC" with a HEIC photo
    When the interface registers the path of "IMG_0042.HEIC"
    Then the registration is refused with the code "attachment.unsupported_type" and the parameters:
      | name      | IMG_0042.HEIC |
      | mediaType | image/heic    |
    And no attachment is stored

  Scenario: a HEIC photo the platform fails to convert is refused with its own code
    Given the platform fails to convert HEIC photos
    And the user's disk holds the image "IMG_0042.HEIC" with a HEIC photo
    When the interface registers the path of "IMG_0042.HEIC"
    Then the registration is refused with the code "attachment.conversion_failed" and the parameters:
      | name | IMG_0042.HEIC |
    And no attachment is stored

  Scenario: an AVIF image stays refused, even where HEIC photos are converted
    Given the platform converts HEIC photos to JPEG
    And the user's disk holds the image "photo.avif" with an AVIF image
    When the interface registers the path of "photo.avif"
    Then the registration is refused with the code "attachment.unsupported_type" and the parameters:
      | name      | photo.avif |
      | mediaType | image/avif |

  Scenario Outline: an image over the long side of <provider> is downscaled, its aspect ratio kept
    Given the model is <provider>
    And the user registered "wide.png" holding a PNG image of 2100×1050 pixels
    When the user sends "Look" with "wide.png"
    Then the image of "wide.png" reaches the model as "image/png", of <width>×<height> pixels

    Examples:
      | provider                   | width | height |
      | a Claude model             | 1568  | 784    |
      | an OpenAI-compatible model | 2048  | 1024   |

  Scenario: an image over the byte limit of the model is made smaller until it fits
    Given the model takes images of at most 100 KB
    And the user registered "scan.png" holding a noisy PNG image of 800×600 pixels
    When the user sends "Look" with "scan.png"
    Then the image of "scan.png" reaches the model in at most 100 KB, base64-encoded
    And the image of "scan.png" that reaches the model keeps the aspect ratio of 800×600

  Scenario Outline: the EXIF orientation <orientation> is applied before sending
    Given the user registered "portrait.jpg" holding a JPEG photo of 80×60 pixels with the EXIF orientation <orientation>
    When the user sends "Look" with "portrait.jpg"
    Then the image of "portrait.jpg" reaches the model as "image/jpeg", of <width>×<height> pixels

    Examples:
      | orientation | width | height |
      | 1           | 80    | 60     |
      | 3           | 80    | 60     |
      | 6           | 60    | 80     |
      | 8           | 60    | 80     |

  Scenario: no EXIF metadata reaches the model, and the stored original is unchanged
    Given the user registered "holiday.jpg" holding a JPEG photo with a GPS location and the camera model
    When the user sends "Look" with "holiday.jpg"
    Then the image of "holiday.jpg" that reaches the model carries no EXIF metadata
    And the blob of "holiday.jpg" still holds the original bytes with their EXIF metadata

  Scenario: several images keep their order, each after its file name
    Given the user registered "chart.png" holding a PNG image of 40×30 pixels and "holiday.jpg" holding a JPEG photo of 64×48 pixels
    And the user registered "sticker.webp" holding a WebP image
    When the user sends "Compare them" with "holiday.jpg", "sticker.webp" and "chart.png"
    Then the model receives, in order:
      | text  | Compare them          |
      | text  | [image: holiday.jpg]  |
      | image | holiday.jpg           |
      | text  | [image: sticker.webp] |
      | image | sticker.webp          |
      | text  | [image: chart.png]    |
      | image | chart.png             |

  Scenario: a new message with more images than the model takes in one request is refused
    Given the model takes at most 2 images per request
    And the user registered "a.png" holding a PNG image of 40×30 pixels and "b.png" holding a PNG image of 20×20 pixels
    And the user registered "c.png" holding a PNG image of 10×10 pixels
    When the user sends "Look" with "a.png", "b.png" and "c.png"
    Then the send fails with the code "attachment.too_many_images" and the parameters:
      | count | 3                 |
      | limit | 2                 |
      | model | claude-sonnet-5-5 |
    And nothing reaches the model
    And the saved conversation holds no message

  Scenario: earlier images over the model's image count are left out, the oldest first, and the user is told
    Given the user registered "a.png" holding a PNG image of 40×30 pixels and "b.png" holding a PNG image of 20×20 pixels
    And the user sent "Look" with "a.png"
    And the user sent "And this" with "b.png"
    And the model takes at most 2 images per request
    And the user registered "c.png" holding a PNG image of 10×10 pixels
    When the user sends "And these?" with "c.png"
    Then "a.png" reaches the model as the text "[image: a.png — not shown, over the model's image limit]"
    And the image of "b.png" reaches the model
    And the image of "c.png" reaches the model
    And the interface is told with the code "attachment.images_trimmed" and the parameters:
      | model | claude-sonnet-5-5 |
      | count | 1                 |
      | names | a.png             |
    And the conversation still holds the attachment "a.png"

  Scenario: a text-only message goes through after a switch to a model that takes fewer images
    Given the user registered "a.png" holding a PNG image of 40×30 pixels and "b.png" holding a PNG image of 20×20 pixels
    And the user sent "Look" with "a.png"
    And the user sent "And this" with "b.png"
    And the model takes at most 1 image per request
    When the user sends "Which one is bigger?" with no attachment
    Then the message is sent to the model
    And "a.png" reaches the model as the text "[image: a.png — not shown, over the model's image limit]"
    And the image of "b.png" reaches the model

  Scenario: earlier images over the model's byte budget per request are left out
    Given the user registered "scan.png" holding a noisy PNG image of 200×150 pixels
    And the user sent "Look" with "scan.png"
    And the model takes at most 200 KB of images per request
    And the user registered "scan2.png" holding a noisy PNG image of 210×150 pixels
    When the user sends "And this one?" with "scan2.png"
    Then "scan.png" reaches the model as the text "[image: scan.png — not shown, over the model's image limit]"
    And the image of "scan2.png" reaches the model
    And the interface is told with the code "attachment.images_trimmed" and the parameters:
      | model | claude-sonnet-5-5 |
      | count | 1                 |
      | names | scan.png          |

  Scenario: a decompression bomb is refused from its header when it is attached
    Given the user's disk holds the image "bomb.png" with a PNG header claiming 20000×20000 pixels
    When the interface registers the path of "bomb.png"
    Then the registration is refused with the code "attachment.image_too_large" and the parameters:
      | name   | bomb.png |
      | width  | 20000    |
      | height | 20000    |
    And no attachment is stored

  Scenario: a file that only looks like an image is refused when it is attached
    Given the user's disk holds the image "broken.png" with a PNG signature over garbage
    When the interface registers the path of "broken.png"
    Then the registration is refused with the code "attachment.image_unreadable" and the parameters:
      | name | broken.png |
    And no attachment is stored

  Scenario Outline: <provider> receives each image after its file name, as <form>
    Given the model is served by the <provider> adapter
    And the user registered "holiday.jpg" holding a JPEG photo of 64×48 pixels and "chart.png" holding a PNG image of 40×30 pixels
    When the user sends "Compare them" with "holiday.jpg" then "chart.png"
    Then the request sent to the provider holds, in order:
      | text   | Compare them         |
      | text   | [image: holiday.jpg] |
      | <form> | image/jpeg           |
      | text   | [image: chart.png]   |
      | <form> | image/png            |

    Examples:
      | provider          | form        |
      | Anthropic         | image block |
      | OpenAI-compatible | data URL    |
