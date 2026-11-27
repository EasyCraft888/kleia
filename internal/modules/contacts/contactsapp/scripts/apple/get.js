// appleGet: one person of Contacts by its id.
// in:  {"account": "", "id": "<person id>"}
// out: {"person": <person>}

function run(argv) {
  return main(argv, function (App, input) {
    var id = text(input.id);
    if (id === '') {
      fail('not_found');
    }
    var ps = App.people.whose({ id: id });
    var r = read(ps);
    if (r.id.length === 0) {
      fail('not_found');
    }
    return { person: person(r, 0, memberships(App)[r.id[0]] || []) };
  });
}
