# language: en
@E17-3
Feature: Model capabilities for attachments
  Before sending, Kleia knows which attachments the selected model reads
  natively (images, PDF documents) and, when known, its image size and
  count limits, and tells the interface. Anthropic models are declared;
  an OpenAI-compatible server is asked (LM Studio, Ollama, OpenRouter);
  the provider setting native_attachments overrides what the server
  reports, for the servers that report nothing.

  An image sent to a model that cannot read images is refused, never
  dropped silently. Earlier images of a conversation that switches to such
  a model reach it as a placeholder naming the file, and the user is told
  once, at the switch.

  Server answers are hand-written fixtures in
  internal/modules/providers/openai/testdata/discovery/: no network.

  Scenario: Anthropic models read images and PDF documents, with their limits
    Given the provider "anthropic" of kind "anthropic" offers the model "claude-opus-5-5"
    When the interface lists the models
    Then the model "claude-opus-5-5" reads natively "image, pdf"
    And the model "claude-opus-5-5" takes images up to 5242880 bytes, 100 per request

  Scenario Outline: an OpenAI-compatible server tells what <model> reads (<server>)
    Given the <server> server offers the model "<model>"
    When the interface lists the models
    Then the model "<model>" reads natively "<kinds>"
    And the model "<model>" has no known image limits

    Examples:
      | server     | model                   | kinds      |
      | LM Studio  | gemma-vision            | image      |
      | LM Studio  | qwen3-8b                |            |
      | Ollama     | llava                   | image      |
      | Ollama     | llama3.2                |            |
      | OpenRouter | google/gemini-2.5-flash | image, pdf |
      | OpenRouter | openai/gpt-5-mini       | image      |
      | OpenRouter | meta/llama-tiny         |            |
      | OpenAI     | gpt-5-mini              |            |

  Scenario Outline: the provider setting overrides what the server reports (<server>, <setting>)
    Given the <server> server offers the model "<model>"
    And the settings file declares for that provider native_attachments: <setting>
    When the interface lists the models
    Then the model "<model>" reads natively "<kinds>"

    Examples:
      | server    | model        | setting      | kinds      |
      | OpenAI    | llava        | [image]      | image      |
      | OpenAI    | gpt-5-mini   | [image, pdf] | image, pdf |
      | LM Studio | gemma-vision | []           |            |

  Scenario: an unknown kind in the provider setting is refused
    Given the LM Studio server offers the model "qwen3-8b"
    And the settings file declares for that provider native_attachments: [image, audio]
    Then the settings file is refused with a native_attachments problem naming the kind "audio"

  Scenario Outline: an image sent to a model without image support fails, nothing is sent (<part>)
    Given the LM Studio server offers the model "qwen3-8b"
    When the user sends "What is on it?" with <part> "holiday.jpg" to that model
    Then the message is refused with the code "attachment.unsupported_by_model" and the parameters:
      | kind  | image    |
      | model | qwen3-8b |
    And the model received no request
    And the conversation holds no message

    Examples:
      | part                |
      | an inline image     |
      | an image attachment |

  Scenario: an image sent to a model that reads images reaches it
    Given the LM Studio server offers the model "gemma-vision"
    When the user sends "What is on it?" with an inline image "holiday.jpg" to that model
    Then the request sent to the model holds the image

  Scenario: switching to a model without image support replaces earlier images by a placeholder, and the user is told once
    Given the LM Studio server offers the models "gemma-vision" and "qwen3-8b"
    And the conversation "trip" with "gemma-vision" holds the image attachment "holiday.jpg" and an inline image
    When the user switches the conversation "trip" to "qwen3-8b"
    Then the user is told with the code "attachment.images_omitted" and the parameters:
      | model | qwen3-8b    |
      | count | 2           |
      | names | holiday.jpg |
    When the user sends "And now?" in the conversation "trip"
    Then the request sent to the model holds the text "[image: holiday.jpg — not shown, the current model can't read images]"
    And the request sent to the model holds the text "[image — not shown, the current model can't read images]"
    And the request sent to the model holds no image
    And the conversation "trip" still holds the image attachment "holiday.jpg" and the inline image
    And the user was told 1 time

  Scenario: switching to a model that reads images tells nothing
    Given the LM Studio server offers the models "gemma-vision" and "qwen3-8b"
    And the conversation "trip" with "qwen3-8b" holds the image attachment "holiday.jpg" and an inline image
    When the user switches the conversation "trip" to "gemma-vision"
    Then the user was told 0 times
