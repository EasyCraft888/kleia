package contactsapp

// The JSON contract of the scripts, the same for both apps.

// Account is an account of the app, as the accounts script reports it
// (classic Outlook only): the StoreID of its delivery store, its name and
// its addresses.
type Account struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// Group is a group of the app: a group of Contacts, a contact folder of
// Outlook.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Value is an email address, a phone number or a URL, and the app's label
// of it: Contacts' own ("_$!<Home>!$_", "home", "iPhone"…), Outlook's
// "home", "work", "mobile" or "other".
type Value struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Address is a postal address and the app's label of it.
type Address struct {
	Street     string `json:"street"`
	City       string `json:"city"`
	Region     string `json:"region"`
	PostalCode string `json:"postalCode"`
	Country    string `json:"country"`
	Label      string `json:"label"`
}

// Person is a contact as a script prints it. ID is the app's id: Contacts'
// id, Outlook's EntryID. Version is its last modification, ISO 8601 in
// UTC. Birthday is YYYY-MM-DD, or --MM-DD without a year, empty when none.
// Groups are the ids of its groups.
type Person struct {
	ID           string    `json:"id"`
	Version      string    `json:"version"`
	DisplayName  string    `json:"displayName"`
	GivenName    string    `json:"givenName"`
	FamilyName   string    `json:"familyName"`
	Nickname     string    `json:"nickname"`
	Organization string    `json:"organization"`
	JobTitle     string    `json:"jobTitle"`
	Emails       []Value   `json:"emails"`
	Phones       []Value   `json:"phones"`
	Addresses    []Address `json:"addresses"`
	Birthday     string    `json:"birthday"`
	URLs         []string  `json:"urls"`
	Notes        string    `json:"notes"`
	Groups       []string  `json:"groups"`
}

// The inputs of the scripts.
type (
	// accountIn names the account (empty for Contacts).
	accountIn struct {
		Account string `json:"account"`
	}
	// peopleIn is a listing: the contacts of a group (every contact when
	// empty), at most Max.
	peopleIn struct {
		Account string `json:"account"`
		Group   string `json:"group"`
		Max     int    `json:"max"`
	}
	// getIn names a contact by the app's id.
	getIn struct {
		Account string `json:"account"`
		ID      string `json:"id"`
	}
)

// The outputs of the scripts.
type (
	accountsOut struct {
		Accounts []Account `json:"accounts"`
	}
	groupsOut struct {
		Groups []Group `json:"groups"`
	}
	// peopleOut is a listing; Capped tells the app holds more than Max.
	peopleOut struct {
		People []Person `json:"people"`
		Capped bool     `json:"capped"`
	}
	personOut struct {
		Person Person `json:"person"`
	}
)
