// appleSearch: among the "window" most recent messages of a mailbox, those
// matching every criterion given, newest first, at most "limit".
// in:  {"account": "<uuid>", "mailbox": "" | "<name>", "window": n,
//       "limit": n, "text": "", "from": "", "since": "" | "<RFC 3339>",
//       "before": "" | "<RFC 3339>", "unread": bool}
// out: {"messages": [summary, as appleList], "total": <messages in the mailbox>}
// The text is looked for in the subject, then in the content; the sender
// in the sender. Both compare without case, as data: no criterion is ever
// script text.

function run(argv) {
  return main(argv, function (Mail, input) {
    var limit = input.limit;
    var size = input.window;
    if (typeof limit !== 'number' || limit < 1 || limit > 100 || typeof size !== 'number' || size < 1 || size > 500) {
      fail('invalid_argument');
    }
    var mb = mailboxOf(accountOf(Mail, input.account), input.mailbox);
    var n = newest(mb.box, size);
    var want = text(input.text).toLowerCase();
    var from = text(input.from).toLowerCase();
    var since = text(input.since) === '' ? null : new Date(input.since);
    var before = text(input.before) === '' ? null : new Date(input.before);
    var senders = n.msgs.sender();
    var subjects = n.msgs.subject();
    var reads = n.msgs.readStatus();
    if (senders.length !== n.ids.length || subjects.length !== n.ids.length || reads.length !== n.ids.length) {
      fail('failed'); // the mailbox changed between the reads
    }
    var found = [];
    for (var k = 0; k < n.order.length && found.length < limit; k++) {
      var i = n.order[k];
      var d = n.dates[i];
      if ((since !== null && d < since) || (before !== null && d >= before)) {
        continue;
      }
      if ((input.unread === true && reads[i] === true) || (from !== '' && text(senders[i]).toLowerCase().indexOf(from) < 0)) {
        continue;
      }
      if (want !== '' && text(subjects[i]).toLowerCase().indexOf(want) < 0 &&
          text(n.msgs.byId(n.ids[i]).content()).toLowerCase().indexOf(want) < 0) {
        continue;
      }
      found.push(i);
    }
    return { messages: summaries(n, mb.name, found, senders, subjects, reads), total: n.total };
  });
}

function summaries(n, mailbox, picked, senders, subjects, reads) {
  return picked.map(function (i) {
    return {
      id: String(n.ids[i]),
      mailbox: mailbox,
      from: text(senders[i]),
      subject: text(subjects[i]),
      date: iso(n.dates[i]),
      read: reads[i] === true,
      attachments: n.msgs.byId(n.ids[i]).mailAttachments.length > 0,
    };
  });
}
