# Remote transcriber cassettes (E38-2)

Every cassette in `handwritten/` is **hand-written from the documented API
shape, to be replaced by a recording**: none of them was recorded from a
real provider. They follow the OpenAI audio API reference
(`POST /v1/audio/transcriptions`, `verbose_json` and `json` answers, the
`error` object) and Groq's OpenAI-compatible endpoint
(`/openai/v1/audio/transcriptions`, `verbose_json` with `x_groq`).

| Cassette | Stands for |
| --- | --- |
| `whisper1_*` | OpenAI `whisper-1`, `verbose_json` (times relative to the uploaded file) |
| `gpt4o_response_format_refused` | OpenAI `gpt-4o-transcribe` refusing `verbose_json` (400, `param: response_format`) |
| `gpt4o_board_chunk*` | OpenAI `gpt-4o-transcribe`, `json` (text only) |
| `groq_memo_fr` | Groq `whisper-large-v3-turbo`, `verbose_json`, a language name |
| `error_*` | error statuses of an OpenAI-compatible server (`error_404` and `error_405` are a server without the endpoint) |

No audio is kept here: the tests generate their recordings. Recordings of
real providers go in `recorded/`, made by a human with real keys, and
replace the hand-written cassettes they stand for.
