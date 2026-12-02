# language: en
@E38-9
Feature: Document analysis in the settings
  The "Documents" section tells whether the Kleia toolkit, the only reader
  of documents (ADR 0086), reads them, and names the types it reads under
  their translated names. There is no table to fill: "Use the Kleia
  toolkit" chooses it, "Stop reading documents" chooses no one. A toolkit
  on this computer is chosen with no question. A toolkit on another
  computer is marked "Leaves this computer": if the user never consented to
  it, the section first says that the documents leave the computer, and
  saves nothing until confirmed; once consented, it is chosen without
  asking again. A toolkit on another computer chosen without a consent, in
  a file edited by hand, is shown waiting for it, with "Give consent".

  @E47-10
  Scenario: with no reader, the section says that nothing reads the documents and names the types the toolkit reads
    Given the Kleia toolkit is on this computer and reads "pdf, image, office, ebook"
    And no one reads the documents
    When I open the section "Documents"
    Then the status says "Nothing reads your documents. The Kleia toolkit can read: PDF, Images, Office, E-books."
    And the section offers "Use the Kleia toolkit"
    And the section does not offer "Stop reading documents"
    And the section does not say "Leaves this computer"

  @E38-5
  Scenario: with the toolkit on this computer, "Use the Kleia toolkit" chooses it with no question
    Given the Kleia toolkit is on this computer and reads "pdf, image, office, ebook"
    And no one reads the documents
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    Then no dialog asks for a consent
    And the Kleia toolkit is saved as the reader of documents, with no consent recorded

  @E47-10
  Scenario: once chosen, the section says that the toolkit reads the documents and offers to stop
    Given the Kleia toolkit is on this computer and reads "pdf, image, office, ebook"
    And the Kleia toolkit reads the documents
    When I open the section "Documents"
    Then the status says "The Kleia toolkit reads your documents: PDF, Images, Office, E-books."
    And the section does not offer "Use the Kleia toolkit"
    When I click "Stop reading documents"
    Then no one is saved as the reader of documents

  @E38-5
  Scenario: with the toolkit on another computer, "Use the Kleia toolkit" says the documents leave the computer before saving
    Given the Kleia toolkit is on another computer, never consented to, and reads "pdf, image, office, ebook"
    And no one reads the documents
    When I open the section "Documents"
    Then the section says "Leaves this computer"
    When I click "Use the Kleia toolkit"
    Then the dialog "Documents leave this computer" names the Kleia toolkit
    And nothing is saved yet
    When I click "Use the toolkit" in the dialog
    Then the Kleia toolkit is saved as the reader of documents, after the consent to it

  @E38-5
  Scenario: cancelling the question about the toolkit on another computer saves nothing
    Given the Kleia toolkit is on another computer, never consented to, and reads "pdf, image, office, ebook"
    And no one reads the documents
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    And I click "Cancel" in the dialog
    Then no dialog asks for a consent
    And nothing is saved yet

  @E38-5
  Scenario: a toolkit on another computer consented once is chosen with no question
    Given the Kleia toolkit is on another computer, consented to, and reads "pdf, image, office, ebook"
    And no one reads the documents
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    Then no dialog asks for a consent
    And the Kleia toolkit is saved as the reader of documents, with no consent recorded

  Scenario: a toolkit on another computer chosen without a consent waits for it, and "Give consent" records only the consent
    Given the Kleia toolkit is on another computer, never consented to, and reads "pdf, image, office, ebook"
    And the Kleia toolkit reads the documents
    When I open the section "Documents"
    Then the status says "The Kleia toolkit is chosen, on another computer: it reads nothing until you give your consent."
    When I click "Give consent"
    Then the dialog "Documents leave this computer" names the Kleia toolkit
    When I click "Give consent" in the dialog
    Then the consent to the Kleia toolkit is recorded, and nothing else is saved

  # E25-2, E24-6: the background indexer and the attachments of the indexed
  # emails are read through the same reader and the same consent (ADR 0066).

  @E25-2
  Scenario: the consent to a toolkit on another computer says the documents of the indexed folders and the email attachments are sent too
    Given the Kleia toolkit is on another computer, never consented to, and reads "pdf, image, office, ebook"
    And no one reads the documents
    When I open the section "Documents"
    And I click "Use the Kleia toolkit"
    Then the dialog "Documents leave this computer" says the documents of the indexed folders and the email attachments are sent too
