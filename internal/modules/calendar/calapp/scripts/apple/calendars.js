// appleCalendars: the calendars of Calendar.
// in:  {}
// out: {"calendars": [{"id": "<calendarIdentifier>", "name": "...",
//       "writable": true, "default": false}]}

function run(argv) {
  return main(argv, function (Cal) {
    var ids = Cal.calendars.calendarIdentifier();
    var names = Cal.calendars.name();
    var writable = Cal.calendars.writable();
    var out = [];
    for (var i = 0; i < ids.length; i++) {
      out.push({ id: ids[i], name: text(names[i]), writable: writable[i] === true, default: false });
    }
    return { calendars: out };
  });
}
