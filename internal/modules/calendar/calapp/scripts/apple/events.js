// appleEvents: the events of a window, on some calendars (all when the
// list is empty): those that end after "from" and start before "to", and
// the recurring ones that start before "to", as their series (their RRULE
// and excluded dates), expanded by Kleia.
// in:  {"account": "", "calendars": ["<id>"], "from": "<iso>", "to": "<iso>"}
// out: {"events": [<event>]}, an event as item() prints it

function run(argv) {
  return main(argv, function (Cal, input) {
    var from = instant(input.from);
    var to = instant(input.to);
    var want = Array.isArray(input.calendars) ? input.calendars : [];
    var ids = Cal.calendars.calendarIdentifier();
    var out = [];
    for (var c = 0; c < ids.length; c++) {
      if (want.length > 0 && want.indexOf(ids[c]) < 0) {
        continue;
      }
      var cal = Cal.calendars[c];
      var seen = {};
      var sets = [
        cal.events.whose({ _and: [{ startDate: { _lessThan: to } }, { endDate: { _greaterThan: from } }] }),
        cal.events.whose({ _and: [{ startDate: { _lessThan: to } }, { recurrence: { _beginsWith: 'FREQ=' } }] })
      ];
      for (var s = 0; s < sets.length; s++) {
        var evs = sets[s];
        var uids = evs.uid();
        for (var i = 0; i < uids.length; i++) {
          if (seen[uids[i]]) {
            continue;
          }
          seen[uids[i]] = true;
          out.push(item(ids[c], evs[i]));
        }
      }
    }
    for (var w = 0; w < want.length; w++) {
      if (ids.indexOf(want[w]) < 0) {
        fail('calendar_missing');
      }
    }
    return { events: out };
  });
}
