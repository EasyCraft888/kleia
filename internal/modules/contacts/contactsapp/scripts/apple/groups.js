// appleGroups: the top-level groups of Contacts.
// in:  {}
// out: {"groups": [{"id": "<group id>", "name": "..."}]}

function run(argv) {
  return main(argv, function (App) {
    var ids = App.groups.id();
    var names = App.groups.name();
    var out = [];
    for (var i = 0; i < ids.length; i++) {
      out.push({ id: text(ids[i]), name: text(names[i]) });
    }
    return { groups: out };
  });
}
