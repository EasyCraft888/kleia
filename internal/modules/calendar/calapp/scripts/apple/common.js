// Prelude of every Calendar script (JXA, ADR 0029, ADR 0080). A script is
// this prelude followed by its own body, both embedded in Kleia; nothing
// else is ever written into a script. Its only input is argv[0], a JSON
// document parsed as data. It prints one JSON document: {"ok": true,
// "data": ...} or {"error": "<code>"}. Instants are ISO 8601 in UTC; the
// dates of an all-day event "YYYY-MM-DD", its end exclusive. Calendar's
// dictionary has no accounts: "account" is ignored.

var NOT_AUTHORIZED = -1743; // errAEEventNotPermitted
var UNAVAILABLE = [-600, -609, -10810, -10814]; // not running, connection invalid, cannot launch, cannot find
var NOT_FOUND = [-1728, -1719]; // no such object, invalid index
var READ_ONLY = [-10003, -54]; // access not allowed, write permission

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
  if (NOT_FOUND.indexOf(n) >= 0) {
    return 'not_found';
  }
  if (READ_ONLY.indexOf(n) >= 0) {
    return 'read_only';
  }
  return 'failed';
}

// main parses the argument, reaches Calendar and runs body(Cal, input);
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
  var Cal;
  try {
    Cal = Application('Calendar');
  } catch (e) {
    return JSON.stringify({ error: 'app_unavailable' });
  }
  try {
    return JSON.stringify({ ok: true, data: body(Cal, input) });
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

// instant reads an instant of the input.
function instant(v) {
  var d = new Date(text(v));
  if (isNaN(d.getTime())) {
    fail('invalid_argument');
  }
  return d;
}

// when reads a start or an end of the input: an instant, or the local
// midnight of a date of an all-day event.
function when(v, allDay) {
  if (!allDay) {
    return instant(v);
  }
  var m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text(v));
  if (!m) {
    fail('invalid_argument');
  }
  return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
}

// calendarOf is the calendar of the id Kleia was given (its
// calendarIdentifier, never its name).
function calendarOf(Cal, id) {
  if (typeof id !== 'string' || id === '') {
    fail('invalid_argument');
  }
  var i = Cal.calendars.calendarIdentifier().indexOf(id);
  if (i < 0) {
    fail('calendar_missing');
  }
  return Cal.calendars[i];
}

// eventOf is the event of a uid in a calendar: a single event, or the
// series of a recurring one.
function eventOf(cal, uid) {
  if (typeof uid !== 'string' || uid === '') {
    fail('invalid_argument');
  }
  var found = cal.events.whose({ uid: uid });
  if (found.length === 0) {
    fail('not_found');
  }
  return found[0];
}

// writable fails unless the calendar can be written.
function writable(cal) {
  if (!cal.writable()) {
    fail('read_only');
  }
}

// version is what a write compares: the event's last modification.
function version(ev) {
  var d = null;
  try {
    d = ev.stampDate();
  } catch (e) {
    d = null;
  }
  return iso(d);
}

function checkVersion(ev, want) {
  if (typeof want === 'string' && want !== '' && version(ev) !== want) {
    fail('changed');
  }
}

function attendeesOf(ev) {
  var out = [];
  try {
    var names = ev.attendees.displayName();
    var emails = ev.attendees.email();
    for (var i = 0; i < emails.length; i++) {
      out.push({ name: text(names[i]), address: text(emails[i]) });
    }
  } catch (e) {
    out = [];
  }
  return out;
}

// item is an event as the scripts print it, from its properties read one
// by one.
function item(calId, ev) {
  var excluded = [];
  try {
    var x = ev.excludedDates() || [];
    for (var i = 0; i < x.length; i++) {
      excluded.push(iso(x[i]));
    }
  } catch (e) {
    excluded = [];
  }
  return {
    calendar: calId,
    uid: text(ev.uid()),
    start: iso(ev.startDate()),
    end: iso(ev.endDate()),
    allDay: ev.alldayEvent() === true,
    title: text(ev.summary()),
    location: text(ev.location()),
    description: text(ev.description()),
    organizer: { name: '', address: '' },
    attendees: attendeesOf(ev),
    recurrence: text(ev.recurrence()),
    excluded: excluded,
    recurring: text(ev.recurrence()) !== '',
    version: version(ev),
    availability: 'unknown'
  };
}

// apply sets the fields of the input on ev, the end first when the event
// moves later, so that its start never passes its end.
function apply(ev, set) {
  if (typeof set.title === 'string') {
    ev.summary = set.title;
  }
  if (typeof set.location === 'string') {
    ev.location = set.location;
  }
  if (typeof set.description === 'string') {
    ev.description = set.description;
  }
  if (set.start !== undefined) {
    var allDay = set.allDay === true;
    var start = when(set.start, allDay);
    var end = when(set.end, allDay);
    if (end < start) {
      fail('invalid_argument');
    }
    ev.alldayEvent = allDay;
    if (start >= ev.endDate()) {
      ev.endDate = end;
      ev.startDate = start;
    } else {
      ev.startDate = start;
      ev.endDate = end;
    }
  }
}
