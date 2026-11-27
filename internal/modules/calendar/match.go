package calendar

import "strings"

// MatchText tells whether an event matches a search text, the same way
// whatever its source (ADR 0080): every word of text appears, ignoring
// case, in its title, location, description, or the name or address of
// its organizer or of an attendee. An empty text matches every event.
func MatchText(e Event, text string) bool {
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 {
		return true
	}
	fields := []string{e.Title, e.Location, e.Description, e.Organizer.Name, e.Organizer.Address}
	for _, a := range e.Attendees {
		fields = append(fields, a.Name, a.Address)
	}
	haystack := strings.ToLower(strings.Join(fields, "\n"))
	for _, w := range words {
		if !strings.Contains(haystack, w) {
			return false
		}
	}
	return true
}
