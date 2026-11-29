// appleSend: sends one plain-text message from an account, once. A reply
// (replyTo, a Message-ID) goes through Mail's own reply to the original,
// found among the "window" most recent messages of the account's inbox,
// without opening a window; its text and recipients are replaced. Each
// file of "attachments" (absolute paths of the copies Kleia staged for this
// send, ADR 0085) is attached before send(): a path that is not an
// absolute path of an existing regular file, or a message that does not
// then hold every file, discards the message and fails with
// invalid_argument. Mail may read the files after send(), while
// the message is queued: Kleia leaves them for an hour.
// in:  {"account": "<uuid>", "from": "<address>", "to": ["..."], "cc": [...],
//       "bcc": [...], "subject": "...", "text": "...", "replyTo": "" | "<id>",
//       "window": n, "attachments": ["/absolute/path", ...] (optional)}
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
      attach(Mail, msg, input);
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

// attach adds each file of input.attachments to the message's content,
// after its text: only absolute paths of existing regular files (a link, a
// folder or anything else is refused). The message must then hold every
// file: Mail may add them a moment later, or refuse one (its sandbox), so
// the count is polled, a few hundred milliseconds at most.
function attach(Mail, msg, input) {
  var paths = input.attachments;
  if (paths === undefined || paths === null) {
    return;
  }
  if (!Array.isArray(paths)) {
    fail('invalid_argument');
  }
  paths.forEach(function (p) {
    if (typeof p !== 'string' || p.charAt(0) !== '/' || !regularFile(p)) {
      fail('invalid_argument');
    }
    msg.content.attachments.push(Mail.Attachment({ fileName: Path(p) }));
  });
  if (!holds(msg, paths.length)) {
    fail('invalid_argument');
  }
}

// holds tells whether the message holds n attachments, waiting up to
// 5 × 100 ms for Mail to add them.
function holds(msg, n) {
  for (var i = 0; i < 5; i++) {
    if (msg.content.attachments().length === n) {
      return true;
    }
    delay(0.1);
  }
  return msg.content.attachments().length === n;
}

// regularFile tells whether p is an existing regular file, without
// following a link.
function regularFile(p) {
  ObjC.import('Foundation');
  var attrs = $.NSFileManager.defaultManager.attributesOfItemAtPathError($(p), null);
  if (!attrs || attrs.isNil()) {
    return false;
  }
  return ObjC.unwrap(attrs.objectForKey($.NSFileType)) === ObjC.unwrap($.NSFileTypeRegular);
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
