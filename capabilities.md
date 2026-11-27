for which other capabilities could we give provider choice ?

    They already have a port, so they only need the choice and the remote adapters
    - Web search (ports.WebSearch): the user could pick Brave, Tavily, Kagi, a self-hosted SearXNG or Exa.
      #380 (E34-5) already plans a credits-based search, which would be one more provider here.
    - Web page reading (ports.WebFetch, ADR 0047): local reading stays the default. Firecrawl or Jina
      Reader could be options for heavy JavaScript pages. This is the same idea as the document router,
      applied to URLs.
    - Image conversion and analysis (ports.ImageConverter): today it only does HEIC → JPEG. It would only
      become worth it if image analysis (description, tagging) were added, which overlaps with E38-6 (LLM
      vision).
    - Memory (ports.MemoryStore, full-text search only): moving it onto the embedder and the KnowledgeIndex
      would make it benefit from E38-10/11 for free. That isn't really a separate provider choice, and
      it's already partly covered by E25-5 (Memory as a source).

    New capabilities that would be born with the choice
    - Reranking after hybrid search: a local cross-encoder through llama-server, or Cohere, Voyage or Jina.
      This is a natural next step for E38-10/11.
    - Text-to-speech, if the assistant reads its answers aloud: the local default would be Piper and the
      remote options OpenAI TTS or ElevenLabs. It would mirror transcription.
    - Code execution: the local Wasm Python of E13-14 by default, or a remote sandbox (E2B, Modal) for
      heavy workloads. Security policy would weigh heavily here.
    - Image generation, if it's ever in scope.

    Data sources and accounts, where provider choice already partly exists
    - Calendar and contacts (E28/E29): local (CalDAV/CardDAV files), Google, Microsoft. This is
      account-based rather than a single choice per capability.
    - Cloud files (E13-11, rclone): the providers are already rclone's backends.
    - Secrets: the OS keychain by default, or 1Password or Bitwarden through their CLI. This one is
      sensitive and would need its own ADR.

    Model-based tasks that could get their own provider instead of the chat model
    - Titles and summaries: E19 sends them to the "fast" tier.
    - The model routing classifier (E19): it uses the local embedder, so it already depends on E38-10.
