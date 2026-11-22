// appleGet: one message, as read.
// in:  {"account": "<uuid>", "mailbox": "<name>", "id": "<app id>",
//       "maxSource": <characters>}
// out: {"id", "from", "to": [{"name", "address"}], "cc": [...], "subject",
//       "date", "read", "text", "source", "sourceTruncated": bool,
//       "attachments": [{"name", "type", "size"}]}
// The source is the raw message, cut at maxSource characters; the
// attachments are described, never saved.

function run(argv) {
  return main(argv, function (Mail, input) {
    var max = input.maxSource;
    if (typeof max !== 'number' || max < 1) {
      fail('invalid_argument');
    }
    var mb = mailboxOf(accountOf(Mail, input.account), input.mailbox);
    var msg = messageOf(mb.box, input.id);
    var source = text(msg.source());
    var attachments = msg.mailAttachments().map(function (a) {
      return { name: text(a.name()), type: text(a.mimeType()), size: Number(a.fileSize()) || 0 };
    });
    return {
      id: String(msg.id()),
      from: text(msg.sender()),
      to: recipients(msg.toRecipients),
      cc: recipients(msg.ccRecipients),
      subject: text(msg.subject()),
      date: iso(msg.dateReceived()),
      read: msg.readStatus() === true,
      text: text(msg.content()),
      source: source.length > max ? source.slice(0, max) : source,
      sourceTruncated: source.length > max,
      attachments: attachments,
    };
  });
}

function recipients(list) {
  var names = list.name();
  var addresses = list.address();
  var out = [];
  for (var i = 0; i < addresses.length; i++) {
    out.push({ name: text(names[i]), address: text(addresses[i]) });
  }
  return out;
}
