# language: en
@E25-4
Feature: Past conversations as a source of the knowledge index
  A scope can include "Conversations": every past conversation of Kleia, with
  no reference and no rule (ADR 0064, ADR 0066). A conversation is one
  source, its id the reference, with a passage per exchange: the user's text
  and the assistant's answer only — never a tool result, an attachment or a
  summary —, dated by the user's message. So knowledge.search finds a past
  exchange by meaning, with the conversation it comes from and its date.

  A conversation is indexed by the periodic pass once it has been quiet for
  one rescan interval: a conversation still going on is not embedded again
  at each turn. An incognito conversation is never indexed; a deleted
  conversation leaves the index at once. A search never returns a passage of
  the conversation it runs in, and what it returns stays untrusted: it
  taints the conversation that reads it, as every knowledge.search result
  does.

  Background:
    Given the scope "Default" includes the conversations
    And Kleia indexes the conversations, with a periodic pass every hour
    And it is 2026-11-21 at 10:00 for the conversations

  Scenario: a past exchange is found by meaning, with its conversation and its date
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Find me a quiet hotel in Lisbon near the river" and the assistant answered "The Memmo Alfama overlooks the Tagus and is quiet at night."
    When the periodic pass runs over the conversations
    Then a knowledge search from another conversation for "quiet hotel by the river in Lisbon" finds first the conversation "Lisbon trip", dated 2026-11-20, its passage reading "The Memmo Alfama overlooks the Tagus"

  Scenario: only the user's and the assistant's text is indexed, never a tool result
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Which hotels have rooms in Lisbon on Friday?", a tool returned "Avenida Palace availability sheet, internal code XK42Q" and the assistant answered "The Avenida Palace has rooms left for Friday."
    When the periodic pass runs over the conversations
    Then a knowledge search from another conversation for "rooms left at the Avenida Palace" finds first the conversation "Lisbon trip", dated 2026-11-20, its passage reading "The Avenida Palace has rooms left for Friday."
    And no passage of the conversation "Lisbon trip" reads "internal code XK42Q"

  Scenario: a conversation still going on is left for a later pass
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Find me a quiet hotel in Lisbon near the river" and the assistant answered "The Memmo Alfama overlooks the Tagus and is quiet at night."
    And the conversation "Dentist" where, on 2026-11-21 at 09:40, the user wrote "Move my dentist appointment to Thursday" and the assistant answered "Your dentist appointment is now on Thursday at 4 pm."
    When the periodic pass runs over the conversations
    Then the index holds the conversation "Lisbon trip"
    And the index holds nothing of the conversation "Dentist"

  Scenario: an incognito conversation is never indexed
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Find me a quiet hotel in Lisbon near the river" and the assistant answered "The Memmo Alfama overlooks the Tagus and is quiet at night."
    And an incognito conversation where, on 2026-11-20 at 08:00, the user wrote "Find a family lawyer in Porto" and the assistant answered "Here are three family lawyers in Porto."
    When the periodic pass runs over the conversations
    Then the index holds the conversation "Lisbon trip" and no other conversation
    And no passage of any conversation reads "family lawyers in Porto"

  Scenario: a deleted conversation leaves the index at once
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Find me a quiet hotel in Lisbon near the river" and the assistant answered "The Memmo Alfama overlooks the Tagus and is quiet at night."
    And the periodic pass indexed the conversation "Lisbon trip"
    When the user deletes the past conversation "Lisbon trip"
    Then the index holds nothing of the conversation "Lisbon trip", without waiting for a pass

  Scenario: a search never returns a passage of the conversation it runs in
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Find me a quiet hotel in Lisbon" and the assistant answered "The Memmo Alfama is a quiet hotel in Lisbon."
    And the conversation "Hotel booking" where, on 2026-11-19 at 18:00, the user wrote "Book the hotel in Lisbon for Friday" and the assistant answered "The hotel in Lisbon is booked for Friday night."
    And the periodic pass ran over the conversations
    When the user, back in the conversation "Lisbon trip", has Kleia search the knowledge for "hotel in Lisbon"
    Then the search finds the conversation "Hotel booking"
    And the search finds no passage of the conversation "Lisbon trip"

  Scenario: a passage of a tainted past conversation taints the conversation that reads it
    Given the conversation "Lisbon trip" where, on 2026-11-20 at 09:30, the user wrote "Find me a quiet hotel in Lisbon near the river" and the assistant answered "The Memmo Alfama overlooks the Tagus and is quiet at night.", tainted by a web page it read
    And the periodic pass ran over the conversations
    When the user, in a new conversation, has Kleia search the knowledge for "quiet hotel in Lisbon"
    Then the search finds the conversation "Lisbon trip"
    And the new conversation is tainted by the knowledge search
