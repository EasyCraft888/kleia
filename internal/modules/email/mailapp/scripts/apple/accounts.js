// appleAccounts: the accounts of Mail.
// in:  {}
// out: {"accounts": [{"id": "<uuid>", "name": "...", "addresses": ["..."]}]}

function run(argv) {
  return main(argv, function (Mail) {
    var ids = Mail.accounts.id();
    var names = Mail.accounts.name();
    var addresses = Mail.accounts.emailAddresses();
    var out = [];
    for (var i = 0; i < ids.length; i++) {
      out.push({ id: ids[i], name: text(names[i]), addresses: addresses[i] || [] });
    }
    return { accounts: out };
  });
}
