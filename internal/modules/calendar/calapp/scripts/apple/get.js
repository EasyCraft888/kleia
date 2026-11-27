// appleGet: one event of a calendar by its uid: a single event, or the
// series of a recurring one (its occurrences are Kleia's to expand).
// in:  {"account": "", "calendar": "<id>", "uid": "...", "occurrence": ""}
// out: {"event": <event>}

function run(argv) {
  return main(argv, function (Cal, input) {
    var cal = calendarOf(Cal, input.calendar);
    return { event: item(input.calendar, eventOf(cal, input.uid)) };
  });
}
