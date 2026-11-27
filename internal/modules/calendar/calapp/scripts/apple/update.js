// appleUpdate: changes the fields set of a single event, or of the series
// of a recurring one, unless it changed since its version was read. One
// occurrence alone is never written: Kleia refuses it before.
// in:  {"account": "", "calendar": "<id>", "uid": "...", "occurrence": "",
//       "version": "<iso>", "set": {...}}
// out: {}

function run(argv) {
  return main(argv, function (Cal, input) {
    var cal = calendarOf(Cal, input.calendar);
    writable(cal);
    var ev = eventOf(cal, input.uid);
    checkVersion(ev, input.version);
    apply(ev, input.set || {});
    return {};
  });
}
