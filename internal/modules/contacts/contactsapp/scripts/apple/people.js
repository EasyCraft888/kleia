// applePeople: the people of Contacts, or of one of its groups, at most
// "max" of them; "capped" tells Contacts holds more.
// in:  {"account": "", "group": "<group id>" or "", "max": 5000}
// out: {"people": [<person>], "capped": false}

function run(argv) {
  return main(argv, function (App, input) {
    var max = typeof input.max === 'number' && input.max > 0 ? Math.floor(input.max) : 5000;
    var ps = App.people;
    var group = text(input.group);
    if (group !== '') {
      var i = App.groups.id().indexOf(group);
      if (i < 0) {
        fail('group_missing');
      }
      ps = App.groups[i].people;
    }
    var r = read(ps);
    var byPerson = memberships(App);
    var out = [];
    for (var p = 0; p < r.id.length && p < max; p++) {
      out.push(person(r, p, byPerson[r.id[p]] || []));
    }
    return { people: out, capped: r.id.length > max };
  });
}
