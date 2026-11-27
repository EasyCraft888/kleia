// Prelude of every Contacts script (JXA, ADR 0029, ADR 0081). A script is
// this prelude followed by its own body, both embedded in Kleia; nothing
// else is ever written into a script. Its only input is argv[0], a JSON
// document parsed as data. It prints one JSON document: {"ok": true,
// "data": ...} or {"error": "<code>"}. The scripts only read: none sets a
// property, none saves. Contacts' dictionary has no accounts: "account" is
// ignored. A person is printed as:
// {"id": "...", "version": "<iso>", "displayName": "...", "givenName": "...",
//  "familyName": "...", "nickname": "...", "organization": "...",
//  "jobTitle": "...", "emails": [{"value": "...", "label": "..."}],
//  "phones": [{"value": "...", "label": "..."}],
//  "addresses": [{"street": "...", "city": "...", "region": "...",
//  "postalCode": "...", "country": "...", "label": "..."}],
//  "birthday": "YYYY-MM-DD" or "--MM-DD" or "", "urls": ["..."],
//  "notes": "...", "groups": ["<group id>"]}

var NOT_AUTHORIZED = -1743; // errAEEventNotPermitted
var UNAVAILABLE = [-600, -609, -10810, -10814]; // not running, connection invalid, cannot launch, cannot find
var NOT_FOUND = [-1728, -1719]; // no such object, invalid index
var TIMEOUT = -1712; // errAETimeout: Contacts did not answer in time
var NO_YEAR = 1604; // the year Contacts gives a birthday without one

function Failure(code) {
  this.code = code;
}

function fail(code) {
  throw new Failure(code);
}

function codeOf(e) {
  if (e instanceof Failure) {
    return e.code;
  }
  var n = e && e.errorNumber;
  if (n === NOT_AUTHORIZED) {
    return 'automation_denied';
  }
  if (UNAVAILABLE.indexOf(n) >= 0) {
    return 'app_unavailable';
  }
  if (n === TIMEOUT) {
    return 'unreachable';
  }
  if (NOT_FOUND.indexOf(n) >= 0) {
    return 'not_found';
  }
  return 'failed';
}

// main parses the argument, reaches Contacts and runs body(App, input);
// what body returns is the data printed.
function main(argv, body) {
  var input;
  try {
    input = JSON.parse(argv.length === 1 ? argv[0] : '');
  } catch (e) {
    return JSON.stringify({ error: 'invalid_argument' });
  }
  if (typeof input !== 'object' || input === null || Array.isArray(input)) {
    return JSON.stringify({ error: 'invalid_argument' });
  }
  var App;
  try {
    App = Application('Contacts');
  } catch (e) {
    return JSON.stringify({ error: 'app_unavailable' });
  }
  try {
    return JSON.stringify({ ok: true, data: body(App, input) });
  } catch (e) {
    return JSON.stringify({ error: codeOf(e) });
  }
}

function text(v) {
  return typeof v === 'string' ? v : '';
}

function iso(d) {
  return d instanceof Date && !isNaN(d.getTime()) ? d.toISOString() : '';
}

function list(v) {
  return Array.isArray(v) ? v : [];
}

function pad(n) {
  return (n < 10 ? '0' : '') + n;
}

// birthday is a birthDate as the scripts print it, from its local date:
// without its year when Contacts keeps none.
function birthday(d) {
  if (!(d instanceof Date) || isNaN(d.getTime())) {
    return '';
  }
  var md = pad(d.getMonth() + 1) + '-' + pad(d.getDate());
  var y = d.getFullYear();
  if (y <= NO_YEAR) {
    return '--' + md;
  }
  return ('000' + y).slice(-4) + '-' + md;
}

// values pairs the values and the labels of a person's emails, phones or
// URLs.
function values(vs, ls) {
  var out = [];
  vs = list(vs);
  ls = list(ls);
  for (var i = 0; i < vs.length; i++) {
    out.push({ value: text(vs[i]), label: text(ls[i]) });
  }
  return out;
}

// addresses pairs the fields of a person's addresses.
function addresses(a) {
  var out = [];
  var streets = list(a.street);
  for (var i = 0; i < streets.length; i++) {
    out.push({
      street: text(streets[i]),
      city: text(list(a.city)[i]),
      region: text(list(a.state)[i]),
      postalCode: text(list(a.zip)[i]),
      country: text(list(a.country)[i]),
      label: text(list(a.label)[i])
    });
  }
  return out;
}

// person is a person as the scripts print it, from its properties as read
// (r: the arrays of every person read at once, i: its index).
function person(r, i, groups) {
  var urls = [];
  var uv = list(r.urls[i]);
  for (var u = 0; u < uv.length; u++) {
    urls.push(text(uv[u]));
  }
  return {
    id: text(r.id[i]),
    version: iso(r.modificationDate[i]),
    displayName: text(r.name[i]),
    givenName: text(r.firstName[i]),
    familyName: text(r.lastName[i]),
    nickname: text(r.nickname[i]),
    organization: text(r.organization[i]),
    jobTitle: text(r.jobTitle[i]),
    emails: values(r.emails[i], r.emailLabels[i]),
    phones: values(r.phones[i], r.phoneLabels[i]),
    addresses: addresses({
      street: r.street[i], city: r.city[i], state: r.state[i], zip: r.zip[i],
      country: r.country[i], label: r.addressLabels[i]
    }),
    birthday: birthday(r.birthDate[i]),
    urls: urls,
    notes: text(r.note[i]),
    groups: groups
  };
}

// read reads the properties of every person of ps at once: one Apple event
// per property, never one per person.
function read(ps) {
  return {
    id: ps.id(),
    modificationDate: ps.modificationDate(),
    name: ps.name(),
    firstName: ps.firstName(),
    lastName: ps.lastName(),
    nickname: ps.nickname(),
    organization: ps.organization(),
    jobTitle: ps.jobTitle(),
    emails: ps.emails.value(),
    emailLabels: ps.emails.label(),
    phones: ps.phones.value(),
    phoneLabels: ps.phones.label(),
    street: ps.addresses.street(),
    city: ps.addresses.city(),
    state: ps.addresses.state(),
    zip: ps.addresses.zip(),
    country: ps.addresses.country(),
    addressLabels: ps.addresses.label(),
    urls: ps.urls.value(),
    birthDate: ps.birthDate(),
    note: ps.note()
  };
}

// memberships are the group ids of each person id, from the top-level
// groups of Contacts.
function memberships(App) {
  var byPerson = {};
  var ids = App.groups.id();
  for (var g = 0; g < ids.length; g++) {
    var members = App.groups[g].people.id();
    for (var m = 0; m < members.length; m++) {
      if (!byPerson[members[m]]) {
        byPerson[members[m]] = [];
      }
      byPerson[members[m]].push(ids[g]);
    }
  }
  return byPerson;
}
