# language: en
@E28-4
Feature: CardDAV servers and local .vcf files
  Two contacts sources are added by hand from the contacts module's "Add
  an account" form (ADR 0081, § CardDAV and .vcf). A CardDAV account gives
  the server's https:// address (iCloud, Fastmail, Nextcloud…), a username
  and a password: the connect step finds the address books (RFC 6764) and
  the user picks the account's; the password goes to the system keychain,
  never to config.yaml. Contacts are read and written over HTTPS only,
  each write sent with the ETag it was read with; a new card is a vCard
  4.0, an updated one keeps its version. A .vcf account names a file, or a
  folder whose .vcf files are read: the path must be in an allowed folder,
  when saved and at every read; it is read-only, read again on every call,
  and a card that does not parse is skipped.

  The CardDAV server is faked over TLS on loopback (carddavtest), and the
  .vcf files are written to a temporary folder. Nothing reaches the
  network.

  Background:
    Given the allowed folder "Contacts"

  Scenario: the contacts of a .vcf file in an allowed folder, a card that does not parse skipped
    Given the file "Contacts/team.vcf" holds the cards "Bob Martin, Ann Lee" and a card that does not parse
    And the user added the .vcf account "team" for "Contacts/team.vcf"
    When Kleia lists the contacts of "team"
    Then the contacts listed are "Ann Lee, Bob Martin"
    And the contacts of "team" are read-only

  Scenario: the .vcf files of a folder are read, not those of its subfolders
    Given the file "Contacts/team.vcf" holds the cards "Bob Martin"
    And the file "Contacts/family.vcf" holds the cards "Carl Diaz"
    And the file "Contacts/old/2025.vcf" holds the cards "Archived Person"
    And the user added the .vcf account "local" for "Contacts"
    When Kleia lists the contacts of "local"
    Then the contacts listed are "Bob Martin, Carl Diaz"

  Scenario: a .vcf file edited since is seen at the next call
    Given the file "Contacts/team.vcf" holds the cards "Bob Martin"
    And the user added the .vcf account "team" for "Contacts/team.vcf"
    And Kleia listed the contacts of "team"
    When the file "Contacts/team.vcf" is edited to hold the cards "Robert Martin, Ann Lee"
    And Kleia lists the contacts of "team"
    Then the contacts listed are "Ann Lee, Robert Martin"

  Scenario: a .vcf path outside the allowed folders is refused when saved
    Given the file "Elsewhere/secret.vcf" holds the cards "Bob Martin"
    When the user adds the .vcf account "secret" for "Elsewhere/secret.vcf"
    Then the contacts account is refused with the code "contacts.path_not_allowed" naming the account "secret"
    And the configuration file holds no contacts account

  Scenario: a .vcf folder no longer allowed is refused at the next read
    Given the file "Contacts/team.vcf" holds the cards "Bob Martin"
    And the user added the .vcf account "team" for "Contacts/team.vcf"
    When the folder "Contacts" is no longer allowed
    And Kleia tries to list the contacts of "team"
    Then the contacts account is refused with the code "contacts.path_not_allowed" naming the account "team"

  Scenario: a write on .vcf contacts is refused
    Given the file "Contacts/team.vcf" holds the cards "Bob Martin"
    And the user added the .vcf account "team" for "Contacts/team.vcf"
    When Kleia asks to write to the contacts of "team"
    Then the contacts account is refused with the code "contacts.read_only" naming the account "team"
    And the file "Contacts/team.vcf" is unchanged

  Scenario: a CardDAV account is connected from the settings, its password in the keychain
    Given the CardDAV server, faked on loopback, of "alice" with the password "s3cret" has the address books "Contacts" and "Shared (read-only)"
    When the user connects the CardDAV account "dav" of "alice" with the password "s3cret"
    Then the connect step offers the address book "Contacts"
    When the user saves the CardDAV account "dav"
    Then the configuration file holds the CardDAV account "dav" with the address book "Contacts", and no password
    And the system keychain holds the password "s3cret" under "module/contacts/accounts/dav/password"

  Scenario: a CardDAV password the server refuses is refused at connect
    Given the CardDAV server, faked on loopback, of "alice" with the password "s3cret" has the address books "Contacts"
    When the user connects the CardDAV account "dav" of "alice" with the password "wrong"
    Then the CardDAV account is refused with the code "contacts.auth_failed" naming the account "dav"
    And the configuration file holds no contacts account

  Scenario Outline: a CardDAV address that is not https is refused before anything is sent
    Given the CardDAV server, faked on loopback, of "alice" with the password "s3cret" has the address books "Contacts"
    When the user <does> the CardDAV account "dav" at "http://" with the password "s3cret"
    Then the CardDAV account is refused with the code "contacts.tls_required" naming the account "dav"
    And the CardDAV server received no request
    And the configuration file holds no contacts account

    Examples:
      | does     |
      | connects |
      | saves    |

  Scenario: a CardDAV account reads its contacts and their groups
    Given the CardDAV server, faked on loopback, of "alice" with the password "s3cret" has the address books "Contacts"
    And the CardDAV address book "Contacts" holds the vCard 3.0 contact "Bob Martin" in the category "Clients"
    And the CardDAV address book "Contacts" holds the vCard 4.0 contact "Ann Lee"
    And the CardDAV address book "Contacts" holds the group "Family" of "Ann Lee"
    And the user connected and saved the CardDAV account "dav" of "alice" with the password "s3cret"
    When Kleia lists the contacts of "dav"
    Then the contacts listed are "Ann Lee, Bob Martin"
    And the groups of the contacts "dav" are "Clients, Family"
    When Kleia lists the contacts of the group "Family" of "dav"
    Then the contacts listed are "Ann Lee"

  Scenario: a CardDAV account writes contacts with the ETag they were read with
    Given the CardDAV server, faked on loopback, of "alice" with the password "s3cret" has the address books "Contacts"
    And the CardDAV address book "Contacts" holds the vCard 3.0 contact "Bob Martin" in the category "Clients"
    And the user connected and saved the CardDAV account "dav" of "alice" with the password "s3cret"
    When Kleia creates in the contacts of "dav" the contact "Carl Diaz" with the email "carl@diaz.test"
    And Kleia changes the job title of "Bob Martin" in "dav" to "Buyer"
    And Kleia lists the contacts of "dav"
    Then the contacts listed are "Bob Martin, Carl Diaz"
    And the CardDAV card of "Carl Diaz" is a vCard 4.0
    And the CardDAV card of "Bob Martin" is still a vCard 3.0 in the category "Clients", with the job title "Buyer"
    And every write the CardDAV server received carried an If-Match or an If-None-Match

  Scenario: a CardDAV contact changed since it was read is not overwritten
    Given the CardDAV server, faked on loopback, of "alice" with the password "s3cret" has the address books "Contacts"
    And the CardDAV address book "Contacts" holds the vCard 3.0 contact "Bob Martin" in the category "Clients"
    And the user connected and saved the CardDAV account "dav" of "alice" with the password "s3cret"
    And Kleia listed the contacts of "dav"
    When another client changes the contact "Bob Martin" on the CardDAV server
    And Kleia changes the job title of the contact "Bob Martin" it read to "Buyer"
    Then the CardDAV write is refused with the code "contacts.contact_changed"
    And the CardDAV card of "Bob Martin" is as the other client left it
