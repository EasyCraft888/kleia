// Prelude of every Apple Mail script (JXA, ADR 0029). A script is this
// prelude followed by its own body, both embedded in Kleia; nothing else is
// ever written into a script. Its only input is argv[0], a JSON document
// parsed as data. It prints one JSON document: {"ok": true, "data": ...}
// or {"error": "<code>"}. No script sets a read mark, moves or deletes a
// message.

var NOT_AUTHORIZED = -1743; // errAEEventNotPermitted
var UNAVAILABLE = [-600, -609, -10810, -10814]; // not running, connection invalid, cannot launch, cannot find
var NOT_FOUND = [-1728, -1719]; // no such object, invalid index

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
  return 'failed';
}

// main parses the argument, reaches Mail and runs body(Mail, input); what
// body returns is the data printed.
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
  var Mail;
  try {
    Mail = Application('Mail');
  } catch (e) {
    return JSON.stringify({ error: 'app_unavailable' });
  }
  try {
    return JSON.stringify({ ok: true, data: body(Mail, input) });
  } catch (e) {
    return JSON.stringify({ error: codeOf(e) });
  }
}

function text(v) {
  return typeof v === 'string' ? v : '';
}

// accountOf is the Mail account of the id Kleia stored (its id(), never its
// name).
function accountOf(Mail, id) {
  if (typeof id !== 'string' || id === '') {
    fail('invalid_argument');
  }
  var ids = Mail.accounts.id();
  var i = ids.indexOf(id);
  if (i < 0) {
    fail('account_missing');
  }
  return Mail.accounts[i];
}

// mailboxOf is the account's mailbox of that name, the inbox when empty,
// compared without case; and its own name.
function mailboxOf(account, name) {
  var want = text(name) === '' ? 'INBOX' : name;
  var names = account.mailboxes.name();
  for (var i = 0; i < names.length; i++) {
    if (names[i].toUpperCase() === want.toUpperCase()) {
      return { box: account.mailboxes[i], name: names[i] };
    }
  }
  fail('mailbox_missing');
}

// newest are the indexes of the mailbox's messages, newest first, at most
// n, and the bulk properties read with one event each.
function newest(box, n) {
  var msgs = box.messages;
  var ids = msgs.id();
  var dates = msgs.dateReceived();
  if (dates.length !== ids.length) {
    fail('failed'); // the mailbox changed between the two reads
  }
  var order = [];
  for (var i = 0; i < ids.length; i++) {
    order.push(i);
  }
  order.sort(function (a, b) {
    return dates[b] - dates[a];
  });
  return { msgs: msgs, ids: ids, dates: dates, order: order.slice(0, n), total: ids.length };
}

// messageOf is a message of the mailbox by the app's id.
function messageOf(box, id) {
  var n = Number(id);
  if (typeof id !== 'string' || !isFinite(n) || n <= 0 || Math.floor(n) !== n) {
    fail('invalid_argument');
  }
  var msg = box.messages.byId(n);
  msg.id(); // fails with -1728 when the message is gone
  return msg;
}

function iso(d) {
  return d instanceof Date && !isNaN(d.getTime()) ? d.toISOString() : '';
}
