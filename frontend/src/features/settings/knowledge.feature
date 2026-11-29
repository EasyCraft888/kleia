# language: en
@E16-8
Feature: Semantic search in the settings
  The "Semantic search" section lists the indexed files and folders with
  their state, adds some with the native picker and removes them. It shows
  the indexing progress. The user chooses a configured provider, or no
  embedder (the default since E38-17: Kleia embeds no engine, and semantic
  search is off until one is chosen); a remote provider warns that the
  indexed content leaves the computer, and changing the engine announces a
  full reindex before it is confirmed.

  Background:
    Given the indexed sources:
      | path                 | kind    | files | chunks |
      | /Users/me/Notes      | folder  | 12    | 48     |
      | /Users/me/plan.md    | file    | 1     | 3      |
      | /Users/me/Old        | missing | 0     | 0      |
      | /Users/me/memo.txt   | file    | 1     | 1      |
    And the configured providers "openai" (remote) and "lmstudio" (local)

  Scenario: the sources are listed with their state
    When I open the section "Semantic search"
    Then the source "/Users/me/Notes" shows "12 files, 48 passages"
    And the source "/Users/me/plan.md" shows "1 file, 3 passages"
    And the source "/Users/me/Old" shows "Not found"
    And the source "/Users/me/memo.txt" shows "1 file, 1 passage"

  Scenario: add files and folders with the native picker
    Given the picker returns "/Users/me/Projects" and "/Users/me/todo.txt"
    When I open the section "Semantic search"
    And I click "Add files or folders"
    Then the sources "/Users/me/Projects" and "/Users/me/todo.txt" are added

  Scenario: remove a source
    When I open the section "Semantic search"
    And I click "Remove /Users/me/Old"
    Then the source "/Users/me/Old" is removed

  Scenario: the indexing progress is shown as it changes
    When I open the section "Semantic search"
    And the indexer reports 3 of 13 files, now on "/Users/me/Notes/budget.md"
    Then the section shows "Indexing: 3 of 13 files."
    And the section shows "Now: /Users/me/Notes/budget.md"

  Scenario: a failed indexing shows the translated error
    When I open the section "Semantic search"
    And the indexer fails with the code "knowledge.embedder_unauthorized"
    Then the section shows "Indexing stopped."
    And the section shows "The embedding provider refused the API key."

  @E38-17
  Scenario: with no embedder chosen, the section says semantic search is off
    When I open the section "Semantic search"
    Then the embedder "No embedder" is chosen
    And the section shows "Semantic search is off: nothing is indexed nor searched until you choose an engine."
    And the section does not mention a search model to download

  @E38-17
  Scenario: a pass without an embedder points to the settings
    When I open the section "Semantic search"
    And the indexer fails with the code "embedding.not_configured"
    Then the section shows "Indexing stopped."
    And the section shows "No embedding engine is chosen: semantic search is off. Choose one in Settings › Semantic search."

  Scenario: choosing a remote provider warns, and changing the engine announces a full reindex
    When I open the section "Semantic search"
    And I choose "With a provider"
    And I choose the provider "openai", the model "text-embedding-3-small" and the size 1536
    Then the section shows "The content of your indexed files is sent to openai."
    When I click "Change the engine"
    Then the dialog "Index everything again?" asks for a confirmation
    And the embedder is not saved yet
    When I click "Change and reindex"
    Then the embedder "openai" / "text-embedding-3-small" / 1536 is saved

  Scenario: a local provider does not warn
    When I open the section "Semantic search"
    And I choose "With a provider"
    And I choose the provider "lmstudio", the model "nomic-embed-text" and the size 768
    Then the section does not warn that content leaves the computer

  @E38-17
  Scenario: choosing no embedder is confirmed too
    Given the embedder is "openai" / "text-embedding-3-small" / 1536
    When I open the section "Semantic search"
    And I choose "No embedder"
    And I click "Change the engine"
    And I click "Change and reindex"
    Then the embedder "" / "" / 0 is saved

  # E38-10: "Test" sends one probe text to the provider of the form and
  # shows the size of its vectors, or the translated refusal; it saves
  # nothing.

  @E38-10
  Scenario: testing a provider's model shows its size and fills the empty size field
    Given the provider answers the test with vectors of 1536 values
    When I open the section "Semantic search"
    And I choose "With a provider"
    And I choose the provider "openai" and the model "text-embedding-3-small", leaving the size empty
    And I click "Test"
    Then the section shows "This model gives vectors of 1536 values."
    And the size field shows 1536
    And the embedder "openai" / "text-embedding-3-small" / 0 was tested
    And the embedder is not saved yet

  @E38-10
  Scenario: a model whose size differs from the size given shows the translated refusal
    Given the provider refuses the test with the code "knowledge.embedder_dimensions_mismatch", expecting 1536 and getting 1024
    When I open the section "Semantic search"
    And I choose "With a provider"
    And I choose the provider "openai", the model "text-embedding-3-small" and the size 1536
    And I click "Test"
    Then the section shows "This model gives vectors of 1024 values, not 1536."
    And the size field shows 1536

  # E38-12: the vector store is where the index lives, on this computer (the
  # default) or on a Qdrant server. A server on another computer, unless
  # marked trusted, receives the indexed content: the confirmation of the
  # switch says so, and confirming is the consent. Every switch announces a
  # full reindex. "Test the connection" only reads the server and saves
  # nothing. The last failure of the store is shown with the store.

  @E38-12
  Scenario: choosing a Qdrant on another host asks the consent and announces a full reindex
    When I open the section "Semantic search"
    And I choose the vector store "Qdrant"
    And I enter the address "https://qdrant.example.com:6333", the API key "qd-secret-4711" and the collection "notes"
    And I click "Change the store"
    Then the dialog "Index everything again?" says "The content of your indexed files is sent to qdrant.example.com."
    And the store is not saved yet
    When I click "Change and reindex"
    Then the store "https://qdrant.example.com:6333" / "notes", not trusted, is saved with the key "qd-secret-4711"

  @E38-12
  Scenario Outline: a Qdrant on this computer or marked trusted announces the reindex without asking the consent
    When I open the section "Semantic search"
    And I choose the vector store "Qdrant"
    And I enter the address "<address>", <trust>
    And I click "Change the store"
    Then the dialog "Index everything again?" does not say that content leaves the computer

    Examples:
      | address                         | trust          |
      | http://localhost:6333           | not trusted    |
      | http://127.0.0.1:6333           | not trusted    |
      | https://qdrant.example.com:6333 | marked trusted |

  @E38-12
  Scenario: testing the connection reports it works and saves nothing
    Given the store answers the connection test
    When I open the section "Semantic search"
    And I choose the vector store "Qdrant"
    And I enter the address "https://qdrant.example.com:6333", the API key "qd-secret-4711" and the collection "notes"
    And I click "Test the connection"
    Then the vector store shows "Connected to the server."
    And the connection to "https://qdrant.example.com:6333" / "notes" was tested
    And the store is not saved yet

  @E38-12
  Scenario: an unreachable store is shown with the store, translated
    Given the vector store is Qdrant at "https://qdrant.example.com:6333" and its last error is "knowledge.store_unreachable"
    When I open the section "Semantic search"
    Then the vector store offers "On this computer (default)" and "Qdrant", "Qdrant" chosen
    And the vector store shows "The knowledge server is not answering. Check its address and try again."

  # E45-5: the Kleia toolkit's index is the third store, one index per
  # computer. It has no address, collection or key of its own: it uses the
  # toolkit's, shown read only with a way to the toolkit's section. A
  # toolkit on another computer, unless trusted, receives the indexed
  # content: the confirmation of the switch says so, and confirming is the
  # consent.

  @E45-5
  Scenario: choosing the Kleia toolkit's index on another computer asks the consent and announces a full reindex
    Given the Kleia toolkit is at "https://toolkit.example.com", on another computer
    When I open the section "Semantic search"
    And I choose the vector store "Kleia toolkit"
    Then the vector store shows "Uses the Kleia toolkit at https://toolkit.example.com."
    And the vector store asks for no address, key or collection
    When I click "Change the store"
    Then the dialog "Index everything again?" says "The content of your indexed files is sent to toolkit.example.com."
    When I click "Change and reindex"
    Then the Kleia toolkit's index is saved, with no address and no key

  @E45-5
  Scenario: the Kleia toolkit's index on this computer announces the reindex without asking the consent
    Given the Kleia toolkit is at "http://127.0.0.1:8765", on this computer
    When I open the section "Semantic search"
    And I choose the vector store "Kleia toolkit"
    And I click "Change the store"
    Then the dialog "Index everything again?" does not say that content leaves the computer

  @E45-5
  Scenario: testing the Kleia toolkit's index shows a toolkit with no index, translated
    Given the Kleia toolkit is at "http://127.0.0.1:8765", on this computer
    And the store test answers "knowledge.store_not_hosted"
    When I open the section "Semantic search"
    And I choose the vector store "Kleia toolkit"
    And I click "Test the connection"
    Then the vector store shows "This Kleia toolkit does not host a semantic index. Enable it on the server (see the Kleia toolkit page of the user guide), or choose another store."
    And the Kleia toolkit's index was tested
    And the store is not saved yet

  @E45-5
  Scenario: the toolkit's Qdrant refusing its key asks for no key
    Given the vector store is the Kleia toolkit's index at "http://127.0.0.1:8765" and its last error is "knowledge.store_unauthorized"
    When I open the section "Semantic search"
    Then the vector store offers "On this computer (default)", "Qdrant" and "Kleia toolkit", "Kleia toolkit" chosen
    And the vector store shows "The toolkit's Qdrant refused the toolkit's own key: its operator must check KLEIA_TOOLKIT_QDRANT_API_KEY on the server."

  @E45-5
  Scenario: the toolkit's address is changed in the Kleia toolkit section
    Given the vector store is the Kleia toolkit's index at "http://127.0.0.1:8765" and its last error is ""
    When I open the section "Semantic search"
    And I click "Change it in the Kleia toolkit section"
    Then the section "Kleia toolkit" is shown

  # E23-5: the sources live in named scopes (ADR 0064). The default scope
  # is the one the assistant searches; it cannot be deleted. Files, folders,
  # emails (E24-7) and, since E25-3, the notes are offered: the other kinds come with their
  # modules.

  @E23-5
  Scenario: the scopes are listed by name, the default one marked
    Given the scope "Work" holds the folder "/Users/me/Projects"
    When I open the section "Semantic search"
    Then the scope "Default" is marked as the default one
    And the scope "Work" lists the source "/Users/me/Projects"
    And only files, folders, the notes, the conversations, the memory, contacts and emails are offered as sources

  @E23-5
  Scenario: create a scope
    When I open the section "Semantic search"
    And I create the scope "Family"
    Then the scope "Family" is created

  @E23-5
  Scenario: rename a scope
    Given the scope "Work" holds the folder "/Users/me/Projects"
    When I open the section "Semantic search"
    And I rename the scope "Work" to "Office"
    Then the scope "Work" is renamed "Office"

  @E23-5
  Scenario: delete a scope
    Given the scope "Work" holds the folder "/Users/me/Projects"
    When I open the section "Semantic search"
    And I click "Delete Work"
    Then the scope "Work" is deleted

  @E23-5
  Scenario: the default scope cannot be deleted
    When I open the section "Semantic search"
    Then the button "Delete Default" is disabled
    And the section shows "The assistant searches this scope. It cannot be deleted."

  @E23-5
  Scenario: a scope the backend refuses shows the message of its code
    When I open the section "Semantic search"
    And I create the scope " "
    Then the section shows "Give the scope a name."

  @E23-5
  Scenario: add files to another scope than the default one
    Given the scope "Work" holds the folder "/Users/me/Projects"
    And the picker returns "/Users/me/todo.txt"
    When I open the section "Semantic search"
    And I click "Add files or folders" in the scope "Work"
    Then "/Users/me/todo.txt" is added to the scope "Work"

  @E23-5
  Scenario: exclude a folder from a source, and include it again
    Given the picker returns "/Users/me/Notes/private"
    When I open the section "Semantic search"
    And I click "Exclude a folder from /Users/me/Notes"
    Then "/Users/me/Notes/private" is excluded from "/Users/me/Notes" in the default scope
    Given the source "/Users/me/Notes" excludes "/Users/me/Archive/2019"
    When I open the section "Semantic search" again
    Then the section shows "Except /Users/me/Archive/2019"
    When I click "Include /Users/me/Archive/2019 again"
    Then "/Users/me/Archive/2019" is included again in "/Users/me/Notes" of the default scope

  # E25-3: "Notes" is a source kind of its own — every note of Kleia, with no
  # reference and no rule (notes have no folders). Kleia's own content
  # leaving the computer is confirmed: adding the notes while the embedder
  # or the vector store is remote asks first, and names where they go.

  @E25-3
  Scenario: the notes are added to a scope at once, with no reference and no rule
    Given the embedder is "lmstudio" / "nomic-embed-text" / 768
    And the scope "Work" holds the notes
    When I open the section "Semantic search"
    And I click "Add the notes" in the scope "Default"
    Then the notes are added to the scope "Default", without a picker nor a confirmation
    And the scope "Work" lists the source "Notes", with no folder to exclude
    And the scope "Work" does not offer "Add the notes" again

  @E25-3
  Scenario: adding the notes while the embedder is remote asks for a confirmation first
    Given the embedder is "openai" / "text-embedding-3-small" / 1536
    When I open the section "Semantic search"
    And I click "Add the notes" in the scope "Default"
    Then the dialog "Add your notes?" says "Your notes leave for openai."
    And the notes are not added yet
    When I click "Add the notes" in the dialog
    Then the notes are added to the scope "Default"

  @E25-3
  Scenario: adding the notes while the vector store is remote asks for a confirmation first
    Given the embedder is "lmstudio" / "nomic-embed-text" / 768
    And the vector store is Qdrant at "https://qdrant.example.com:6333", not trusted
    When I open the section "Semantic search"
    And I click "Add the notes" in the scope "Default"
    Then the dialog "Add your notes?" says "Your notes leave for qdrant.example.com."
    And the notes are not added yet

  # E25-2: the files of the indexed folders the indexer could not index (a
  # document unreadable, encrypted, over a limit, or that no module reads)
  # are listed under the indexing, by file name, each with the reason its
  # code gives, in the interface language.

  @E25-2
  Scenario: the files not indexed are listed with their translated reason
    When I open the section "Semantic search"
    And the indexer reports "/Users/me/Notes/scans.pdf" too large and "/Users/me/Notes/report.pdf" read by no module
    Then the section shows "Not indexed (2)"
    And "scans.pdf" is listed as not indexed, with a translated reason
    And "report.pdf" is listed as not indexed, with a translated reason

  # E25-4: "Conversations" is a source kind of its own — every past
  # conversation of Kleia, with no reference and no rule (no date limit in
  # the interface). Like the notes, the conversations leaving the computer
  # are confirmed: adding them while the embedder or the vector store is
  # remote asks first, and names where they go.

  @E25-4
  Scenario: the conversations are added to a scope at once, with no reference and no rule
    Given the embedder is "lmstudio" / "nomic-embed-text" / 768
    And the scope "Work" holds the conversations
    When I open the section "Semantic search"
    And I click "Add the conversations" in the scope "Default"
    Then the conversations are added to the scope "Default", without a picker nor a confirmation
    And the scope "Work" lists the source "Conversations", with no folder to exclude
    And the scope "Work" does not offer "Add the conversations" again

  @E25-4
  Scenario: adding the conversations while the embedder is remote asks for a confirmation first
    Given the embedder is "openai" / "text-embedding-3-small" / 1536
    When I open the section "Semantic search"
    And I click "Add the conversations" in the scope "Default"
    Then the dialog "Add your conversations?" says "Your conversations leave for openai."
    And the conversations are not added yet
    When I click "Add the conversations" in the dialog
    Then the conversations are added to the scope "Default"

  @E25-4
  Scenario: adding the conversations while the vector store is remote asks for a confirmation first
    Given the embedder is "lmstudio" / "nomic-embed-text" / 768
    And the vector store is Qdrant at "https://qdrant.example.com:6333", not trusted
    When I open the section "Semantic search"
    And I click "Add the conversations" in the scope "Default"
    Then the dialog "Add your conversations?" says "Your conversations leave for qdrant.example.com."
    And the conversations are not added yet

  # E25-5: "Memory" is a source kind of its own — every memory Kleia saved,
  # with no reference and no rule. Like the notes, Kleia's own content
  # leaving the computer is confirmed: adding the memory while the embedder
  # or the vector store is remote asks first, and names where it goes.

  @E25-5
  Scenario: the memory is added to a scope at once, with no reference and no rule
    Given the embedder is "lmstudio" / "nomic-embed-text" / 768
    And the scope "Work" holds the memory
    When I open the section "Semantic search"
    And I click "Add the memory" in the scope "Default"
    Then the memory is added to the scope "Default", without a picker nor a confirmation
    And the scope "Work" lists the source "Memory", with no folder to exclude
    And the scope "Work" does not offer "Add the memory" again

  @E25-5
  Scenario: adding the memory while the embedder is remote asks for a confirmation first
    Given the embedder is "openai" / "text-embedding-3-small" / 1536
    When I open the section "Semantic search"
    And I click "Add the memory" in the scope "Default"
    Then the dialog "Add your memory?" says "Your memories leave for openai."
    And the memory is not added yet
    When I click "Add the memory" in the dialog
    Then the memory is added to the scope "Default"

  @E25-5
  Scenario: adding the memory while the vector store is remote asks for a confirmation first
    Given the embedder is "lmstudio" / "nomic-embed-text" / 768
    And the vector store is Qdrant at "https://qdrant.example.com:6333", not trusted
    When I open the section "Semantic search"
    And I click "Add the memory" in the scope "Default"
    Then the dialog "Add your memory?" says "Your memories leave for qdrant.example.com."
    And the memory is not added yet
