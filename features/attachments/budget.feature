# language: en
@E17-15
Feature: Context budget and cost of attachments
  Before sending, the composer asks Kleia what the message would weigh
  with the model of the conversation: the tokens of each attachment, the
  total of the message, its input cost for a priced remote model, and
  whether the message and the conversation may exceed the model's context
  window. One estimator, in the domain (attachment.Estimator), counts an
  attachment the way the agent sends it: an image by the rule of its
  provider on its size once prepared (Anthropic: width × height / 750,
  past 1.15 megapixels once downscaled to them;
  OpenAI: 85 + 170 per tile of 512 pixels, fitted in 2048 and its short
  side brought down to 768), a document read as text by the length of its
  text within the text budget (or of its summary; for an office document,
  its extracted text, sheets cut), a PDF read natively at
  1,500 tokens a page plus its text, within the model's PDF limits (over
  them, it is sent and counted as text). The same estimator counts the
  conversation for its summary. The estimate is approximate: the usage of
  the answer keeps the provider's counts.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images

  Scenario Outline: an image is estimated by the rule of <model>, on its size once prepared
    Given the model is <model>
    And the user registered "photo.png" holding a PNG image of 1600×1200 pixels
    When the interface estimates "Look" with "photo.png"
    Then the estimate of "photo.png" is <tokens> tokens

    Examples:
      | model                    | tokens |
      | a Claude model           | 1,532  |
      | an OpenAI-compatible model | 765  |

  Scenario: a text file is estimated by the length of its text
    Given the model does not read images
    And the user registered "notes.txt" holding 1000 numbered lines
    When the interface estimates "Look" with "notes.txt"
    Then the estimate of "notes.txt" is 2,500 tokens
    And the estimate of the message is the tokens of "notes.txt" and of its text "Look"

  Scenario: a text sent truncated is estimated within the text budget
    Given the model does not read images
    And the attachment settings allow 4 KB of text
    And the user registered "server.log" holding 1000 numbered lines
    When the interface estimates "Look" with "server.log" truncated
    Then the estimate of "server.log" is 1,024 tokens

  Scenario: a text sent summarized is estimated by its summary
    Given the model does not read images
    And the attachment settings allow 4 KB of text
    And a local model is configured
    And the user registered "server.log" holding 1000 numbered lines
    And the local model summarizes the text as "Disk slow at 10:00."
    And the user summarized "server.log"
    When the interface estimates "Look" with "server.log" summarized
    Then the estimate of "server.log" is 5 tokens

  Scenario: a PDF read natively is estimated by its pages, plus its text
    Given the model reads PDFs natively
    And the user registered "report.pdf" holding a PDF of 3 pages
    When the interface estimates "Summarise it" with "report.pdf"
    Then the estimate of "report.pdf" is 4,523 tokens

  Scenario: a PDF over what the model reads natively is estimated by its text
    Given the model is a Claude model
    And the user registered "big.pdf" holding a PDF of 150 pages
    When the interface estimates "Summarise it" with "big.pdf"
    Then the estimate of "big.pdf" is 1,334 tokens
    And the estimate does not warn that the message may exceed the context window

  Scenario: a PDF read as text is estimated by its extracted text
    Given the model does not read images
    And the user registered "report.pdf" holding a PDF of 3 pages
    When the interface estimates "Summarise it" with "report.pdf"
    Then the estimate of "report.pdf" is 23 tokens

  Scenario: an office document is estimated by its extracted text, not by the size of its file
    Given the model does not read images
    And the user registered "minutes.docx" holding a Word document of 100 lines
    When the interface estimates "Summarise it" with "minutes.docx"
    Then the estimate of "minutes.docx" is 723 tokens

  Scenario: a priced remote model gets the estimated input cost of the message
    Given the model does not read images
    And the price grid prices "claude-sonnet-5-5" at 3 per million input tokens and 15 per million output tokens
    And the user registered "notes.txt" holding 1000 numbered lines
    When the interface estimates "Look" with "notes.txt"
    Then the estimated input cost is the tokens of the message at 3 per million

  Scenario: a remote model missing from the price grid has no estimated cost
    Given the model does not read images
    And the price grid prices "another-model" at 3 per million input tokens and 15 per million output tokens
    And the user registered "notes.txt" holding 1000 numbered lines
    When the interface estimates "Look" with "notes.txt"
    Then the estimate has no cost

  Scenario: a local model is free
    Given the model does not read images
    And the conversation's model runs locally
    And the user registered "notes.txt" holding 1000 numbered lines
    When the interface estimates "Look" with "notes.txt"
    Then the estimate is free

  Scenario: a message that would exceed the context window is warned about, and can still be sent
    Given the model has a context window of 4000 tokens
    And the conversation already holds an exchange of about 3000 tokens
    And the user registered "notes.txt" holding 700 numbered lines
    When the interface estimates "Look at this" with "notes.txt"
    Then the estimate warns that the message may exceed the context window
    When the user sends "Look at this" with "notes.txt"
    Then the message is sent to the model

  Scenario: a message within the context window is not warned about
    Given the model has a context window of 4000 tokens
    And the conversation already holds an exchange of about 3000 tokens
    When the interface estimates "Look at this" with no attachment
    Then the estimate does not warn that the message may exceed the context window

  Scenario: the conversation is counted as the model reads it, after its summary
    Given the model has a context window of 4000 tokens
    And the conversation already holds an exchange of about 3000 tokens, covered by its summary
    And the user registered "notes.txt" holding 700 numbered lines
    When the interface estimates "Look at this" with "notes.txt"
    Then the estimate does not warn that the message may exceed the context window

  Scenario: an unknown context window gives no warning
    Given the model's context window is unknown
    And the conversation already holds an exchange of about 300000 tokens
    When the interface estimates "Look at this" with no attachment
    Then the estimate does not warn that the message may exceed the context window

  Scenario: the usage of the answer keeps the provider's counts
    Given the model does not read images
    And the price grid prices "claude-sonnet-5-5" at 3 per million input tokens and 15 per million output tokens
    And the user registered "notes.txt" holding 1000 numbered lines
    When the interface estimates "Look" with "notes.txt"
    And the user sends "Look" with "notes.txt"
    Then the usage of the answer is the provider's counts: 10 input tokens and 5 output tokens
