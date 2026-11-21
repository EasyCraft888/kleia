# language: en
@E7-7
Feature: Taint banner
  As soon as a conversation contains external content, a banner says that
  every action will ask for validation. It stays, including when the
  conversation is reopened.

  Scenario: the banner appears as soon as the conversation is tainted
    Given an open conversation without external content
    Then no taint banner is shown
    When a tool brings external content into the conversation
    Then the banner reads "This conversation contains external content: every action will ask for human validation."

  Scenario: the banner stays when the conversation is reopened
    Given a tainted conversation is reopened
    Then the banner reads "This conversation contains external content: every action will ask for human validation."

  Scenario: the Sources link explains where the content comes from
    Given a tainted conversation is reopened
    When I click "Sources" in the banner
    Then the explanation of external content is opened

  Scenario: the banner is translated
    Given a tainted conversation is reopened in "fr"
    Then the banner reads "Cette conversation contient du contenu extérieur : toutes les actions demanderont une validation humaine."
