// appleSend: sends one plain-text message from an account, once. A reply
// (replyTo, a Message-ID) goes through Mail's own reply to the original,
// found among the "window" most recent messages of the account's inbox,
// without opening a window; its text and recipients are replaced.
// in:  {"account": "<uuid>", "from": "<address>", "to": ["..."], "cc": [...],
//       "bcc": [...], "subject": "...", "text": "...", "replyTo": "" | "<id>",
//       "window": n}
// out: {}
// Once send() is called, any failure leaves the outcome unknown.

function run(argv) {
  return main(argv, function (Mail, input) {
    var account = accountOf(Mail, input.account);
    var from = text(input.from);
    var owned = account.emailAddresses().some(function (a) {
      return text(a).toLowerCase() === from.toLowerCase();
    });
    if (!owned) {
      fail('invalid_argument');
    }
    var msg = text(input.replyTo) === '' ? compose(Mail, input) : reply(Mail, account, input);
    try {
      msg.sender = from;
      msg.subject = text(input.subject);
      msg.content = text(input.text);
      address(Mail, msg, input);
    } catch (e) {
      discard(Mail, msg);
      throw e;
    }
    var sent;
    try {
      sent = msg.send();
    } catch (e) {
      fail('outcome_unknown');
    }
    if (sent === false) {
      fail('outcome_unknown');
    }
    return {};
  });
}

function compose(Mail, input) {
  var msg = Mail.OutgoingMessage({ subject: text(input.subject), content: text(input.text), visible: false });
  Mail.outgoingMessages.push(msg);
  return msg;
}

function reply(Mail, account, input) {
  var size = input.window;
  if (typeof size !== 'number' || size < 1 || size > 500) {
    fail('invalid_argument');
  }
  var want = bare(input.replyTo);
  var mb = mailboxOf(account, '');
  var n = newest(mb.box, size);
  var ids = n.msgs.messageId();
  if (ids.length !== n.ids.length) {
    fail('failed'); // the mailbox changed between the reads
  }
  for (var k = 0; k < n.order.length; k++) {
    var i = n.order[k];
    if (bare(ids[i]) === want) {
      return n.msgs.byId(n.ids[i]).reply({ openingWindow: false, replyToAll: false });
    }
  }
  fail('not_found');
}

function bare(id) {
  return text(id).trim().replace(/^</, '').replace(/>$/, '').toLowerCase();
}

// address replaces the recipients of the message by those given.
function address(Mail, msg, input) {
  [msg.toRecipients, msg.ccRecipients, msg.bccRecipients].forEach(function (list) {
    list().forEach(function (r) {
      Mail.delete(r);
    });
  });
  list(input.to).forEach(function (a) {
    msg.toRecipients.push(Mail.ToRecipient({ address: a }));
  });
  list(input.cc).forEach(function (a) {
    msg.ccRecipients.push(Mail.CcRecipient({ address: a }));
  });
  list(input.bcc).forEach(function (a) {
    msg.bccRecipients.push(Mail.BccRecipient({ address: a }));
  });
}

function list(v) {
  return Array.isArray(v) ? v.filter(function (a) { return typeof a === 'string' && a !== ''; }) : [];
}

// discard removes a message not sent, best effort.
function discard(Mail, msg) {
  try {
    Mail.delete(msg);
  } catch (e) {
    // nothing was sent; the draft may stay in Mail's outgoing messages
  }
}
