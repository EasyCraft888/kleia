// appleDelete: deletes a single event, or the whole series of a recurring
// one, unless it changed since its version was read.
// in:  {"account": "", "calendar": "<id>", "uid": "...", "occurrence": "",
//       "version": "<iso>"}
// out: {}

function run(argv) {
  return main(argv, function (Cal, input) {
    var cal = calendarOf(Cal, input.calendar);
    writable(cal);
    var ev = eventOf(cal, input.uid);
    checkVersion(ev, input.version);
    ev.delete();
    return {};
  });
}
