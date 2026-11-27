package calendar

// PlainText is external text made safe to show on one line, as ADR 0026
// says (the rule the approval details follow): what the agenda panel shows
// of an event's title, location and calendar name.
func PlainText(s string) string { return detailText(s) }
