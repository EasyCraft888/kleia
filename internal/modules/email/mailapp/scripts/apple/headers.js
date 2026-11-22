// appleHeaders: what a reply needs of one message, no body.
// in:  {"account": "<uuid>", "mailbox": "<name>", "id": "<app id>"}
// out: {"from", "subject", "date", "messageId", "headers": "<all headers>"}

function run(argv) {
  return main(argv, function (Mail, input) {
    var mb = mailboxOf(accountOf(Mail, input.account), input.mailbox);
    var msg = messageOf(mb.box, input.id);
    return {
      from: text(msg.sender()),
      subject: text(msg.subject()),
      date: iso(msg.dateReceived()),
      messageId: text(msg.messageId()),
      headers: text(msg.allHeaders()),
    };
  });
}
