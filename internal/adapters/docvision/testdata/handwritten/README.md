# Hand-written cassettes

Responses of the Anthropic Messages API and of an OpenAI chat completion,
written by hand from the public documentation of their streams and errors:
no billed request was made to obtain them (E38-6). They are replayed by
`internal/modules/providers/cassette` (`HTTP <status> <content type>`, a
blank line, the body).

- `anthropic_image.cassette`, `anthropic_pdf.cassette`: the stream of a
  transcription of an image block and of a PDF document block.
- `openai_image.cassette`: the stream of a transcription of an `image_url`
  part, with its usage chunk.
- `anthropic_<status>.cassette`, `openai_<status>.cassette`: an error
  response of that HTTP status.

To be replaced by recordings (`task record:llm`) when a recording of a
vision call is accepted.
