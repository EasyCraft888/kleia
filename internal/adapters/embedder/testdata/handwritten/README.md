# Hand-written embedding answers

These cassettes are **not recordings**. They were written by hand from the
documented shapes of each API's `POST /v1/embeddings` answer, to test
`embedder.Probe` without a network and without a billed request. Their
vectors are made-up numbers; only their shape and size are meaningful.

| Cassette | Stands for | Vector size |
|---|---|---|
| `openai_embeddings` | OpenAI, `text-embedding-3-small` | 1536 |
| `mistral_embeddings` | Mistral, `mistral-embed` | 1024 |
| `compatible_embeddings` | an OpenAI-compatible server (LM Studio, `text-embedding-nomic-embed-text-v1.5`) | 768 |
| `compatible_no_vector` | an OpenAI-compatible server answering a chat model without a vector | none |

Each one answers the probe request:

```
POST /v1/embeddings
{"model": "<model>", "input": ["Kleia"], "encoding_format": "float"}
```

Replace each with a real recording (`testdata/recorded`, `KLEIA_RECORD=1`)
once someone records it with a real key; the recorded Ollama cassettes
already are real.
