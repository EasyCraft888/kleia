// appleList: the newest messages of a mailbox of an account.
// in:  {"account": "<uuid>", "mailbox": "" (the inbox) | "<name>", "limit": n}
// out: {"messages": [{"id": "<app id>", "mailbox": "<name>", "from": "...",
//       "subject": "...", "date": "<RFC 3339>", "read": bool,
//       "attachments": bool}]}, newest first

function run(argv) {
  return main(argv, function (Mail, input) {
    var limit = input.limit;
    if (typeof limit !== 'number' || limit < 1 || limit > 100) {
      fail('invalid_argument');
    }
    var mb = mailboxOf(accountOf(Mail, input.account), input.mailbox);
    var n = newest(mb.box, limit);
    return { messages: summaries(n, mb.name, n.order) };
  });
}

// summaries describes the messages at the indexes picked, with the bulk
// properties of the mailbox; the attachments are counted one by one.
function summaries(n, mailbox, picked) {
  var senders = n.msgs.sender();
  var subjects = n.msgs.subject();
  var reads = n.msgs.readStatus();
  if (senders.length !== n.ids.length || subjects.length !== n.ids.length || reads.length !== n.ids.length) {
    fail('failed'); // the mailbox changed between the reads
  }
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
