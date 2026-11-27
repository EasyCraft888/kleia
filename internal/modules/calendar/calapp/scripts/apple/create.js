// appleCreate: a new single event in a writable calendar. It invites
// no one.
// in:  {"account": "", "calendar": "<id>", "set": {"title": "...",
//       "location": "...", "description": "...", "start": "...",
//       "end": "...", "allDay": false}}
// out: {"uid": "..."}

function run(argv) {
  return main(argv, function (Cal, input) {
    var cal = calendarOf(Cal, input.calendar);
    writable(cal);
    var set = input.set || {};
    var allDay = set.allDay === true;
    var start = when(set.start, allDay);
    var end = when(set.end, allDay);
    if (end < start) {
      fail('invalid_argument');
    }
    var ev = Cal.Event({
      summary: text(set.title),
      location: text(set.location),
      description: text(set.description),
      startDate: start,
      endDate: end,
      alldayEvent: allDay
    });
    cal.events.push(ev);
    return { uid: text(ev.uid()) };
  });
}
