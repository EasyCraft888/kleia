# language: en
@E45-2
Feature: The Kleia toolkit's API key
  A toolkit gateway may require an API key (ADR 0084). The user types it in
  the "Kleia toolkit" section and saves it with the address: it goes to the
  system keychain under provider/kleia_toolkit, bound to the address it was
  saved for, and the configuration file keeps only its reference and that
  address. Every keyed call to the gateway carries it as "authorization:
  Bearer <key>", read from the keychain at each call. A missing or wrong
  key is settings.provider_unauthorized {id: kleia_toolkit}, and the
  section's state says so.

  A new address deletes the key, unless a new one is typed in the same
  save, and a key saved for another host is never sent. The key travels
  over https, or over http to loopback only: anywhere else it is
  settings.insecure_transport, refused at save, and before any call for a
  configuration edited by hand, with nothing dialled. Changing the key
  alone keeps the consents.

  The scenarios drive the Wails service of the section on a real
  configuration file and an in-memory keychain. The toolkit is the real
  gateway on an in-memory gRPC listener, reached by the desktop's gateway
  client; it checks the key before it records a call.

  Background:
    Given the toolkit settings over a configuration file, the clock reading "2026-11-26T09:00:00Z"

  Scenario: the toolkit key is sent with each embedding call
    Given a fake Kleia gateway requiring the key "kleia-toolkit-key-0123456789abcdef" is the toolkit address, serving vectors of 8 values
    And the semantic search embeds with the toolkit, with 8 dimensions
    When the user saves the toolkit key "kleia-toolkit-key-0123456789abcdef" for the toolkit address
    Then the configuration file holds the toolkit key "provider/kleia_toolkit", bound to the gateway's address
    And the keychain holds "kleia-toolkit-key-0123456789abcdef" for the toolkit
    And the toolkit section shows a saved key
    When Kleia embeds a text through the embedder of the settings
    Then the embedding succeeds
    And every Embed call the gateway received carried "Bearer kleia-toolkit-key-0123456789abcdef"

  Scenario: a wrong key is refused by the gateway
    Given a fake Kleia gateway requiring the key "kleia-toolkit-key-0123456789abcdef" is the toolkit address, serving vectors of 8 values
    And the semantic search embeds with the toolkit, with 8 dimensions
    And the user saves the toolkit key "not-the-gateway-key" for the toolkit address
    When Kleia embeds a text through the embedder of the settings
    Then the embedding fails with the code "settings.provider_unauthorized" for "kleia_toolkit"
    And the gateway's embeddings upstream received nothing

  Scenario: a gateway requiring a key refuses a call without one
    Given a fake Kleia gateway requiring the key "kleia-toolkit-key-0123456789abcdef" is the toolkit address, serving vectors of 8 values
    And the semantic search embeds with the toolkit, with 8 dimensions
    When Kleia embeds a text through the embedder of the settings
    Then the embedding fails with the code "settings.provider_unauthorized" for "kleia_toolkit"
    And the gateway's embeddings upstream received nothing

  Scenario: a new address deletes the key, which is not sent there
    Given a fake Kleia gateway requiring the key "kleia-toolkit-key-0123456789abcdef" is the toolkit address, serving vectors of 8 values
    And the semantic search embeds with the toolkit, with 8 dimensions
    And the user saves the toolkit key "kleia-toolkit-key-0123456789abcdef" for the toolkit address
    And a second fake Kleia gateway, requiring no key, serves vectors of 8 values
    When the user saves the address of the second gateway, not trusted, without consenting
    Then the configuration file holds no toolkit key
    And the keychain holds no toolkit key
    And the toolkit section shows no saved key
    When Kleia embeds a text through the embedder of the settings
    Then the embedding succeeds
    And the second gateway received Embed calls, without credential

  Scenario: a key for an http address off this computer is refused at save
    When the user saves the toolkit address "http://192.168.1.10:8765", trusted, with the key "kleia-toolkit-key-0123456789abcdef"
    Then the toolkit save is refused with the code "settings.insecure_transport"
    And the configuration file holds no toolkit address
    And the keychain holds no toolkit key

  Scenario: a key saved for another host is not sent
    Given a fake Kleia gateway requiring no key is the toolkit address, serving vectors of 8 values
    And the semantic search embeds with the toolkit, with 8 dimensions
    And the configuration file is edited by hand to bind the toolkit key "kleia-toolkit-key-0123456789abcdef" to "https://elsewhere.example.com"
    When Kleia embeds a text through the embedder of the settings
    Then the embedding succeeds
    And the gateway received Embed calls, without credential
    And the toolkit section shows no saved key

  Scenario: a key edited by hand for an http address off this computer is never sent
    Given the configuration file is edited by hand to move the toolkit to "http://192.168.1.10:8765", trusted, with the key "kleia-toolkit-key-0123456789abcdef" bound to it
    And the semantic search embeds with the toolkit, with 8 dimensions
    When Kleia embeds a text through the embedder of the settings
    Then the embedding fails with the code "settings.insecure_transport" for "kleia_toolkit"
    And the toolkit client dialled nothing

  Scenario: the section tells whether the gateway is unreachable, refuses the key or is ready
    Given a fake Kleia gateway requiring the key "kleia-toolkit-key-0123456789abcdef" is the toolkit address, serving vectors of 8 values
    When the section asks whether the toolkit answers
    Then the toolkit state is "unauthorized"
    When the user saves the toolkit key "kleia-toolkit-key-0123456789abcdef" for the toolkit address
    And the section asks whether the toolkit answers
    Then the toolkit state is "ready"
    When the fake gateway of the section is stopped
    And the section asks whether the toolkit answers
    Then the toolkit state is "unreachable"

  Scenario: clearing the key deletes it
    Given a fake Kleia gateway requiring the key "kleia-toolkit-key-0123456789abcdef" is the toolkit address, serving vectors of 8 values
    And the semantic search embeds with the toolkit, with 8 dimensions
    And the user saves the toolkit key "kleia-toolkit-key-0123456789abcdef" for the toolkit address
    When the user clears the toolkit key
    Then the configuration file holds no toolkit key
    And the keychain holds no toolkit key
    And the toolkit section shows no saved key
    When Kleia embeds a text through the embedder of the settings
    Then the embedding fails with the code "settings.provider_unauthorized" for "kleia_toolkit"

  Scenario: changing the key alone keeps the consents
    Given transcription, document analysis and embedding use the toolkit at "https://toolkit.example.com", with their consents
    When the user saves the toolkit key "kleia-toolkit-key-0123456789abcdef" for the toolkit address
    Then the configuration file holds the toolkit key "provider/kleia_toolkit", bound to "https://toolkit.example.com"
    And the configuration file records the toolkit consents of transcription, document analysis and embedding on "2026-01-01T00:00:00Z"
