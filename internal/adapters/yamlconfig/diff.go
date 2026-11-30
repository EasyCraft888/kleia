package yamlconfig

import "strings"

// Diff returns the line-by-line differences between two texts: "-" for a
// removed line, "+" for an added line, "␣" for an unchanged line
// (only the lines close to a change are kept).
func Diff(before, after string) string {
	beforeLines, afterLines := lines(before), lines(after)
	// Plus longue sous-suite commune (fichiers de configuration : petits).
	commonLengths := make([][]int, len(beforeLines)+1)
	for i := range commonLengths {
		commonLengths[i] = make([]int, len(afterLines)+1)
	}
	for i := len(beforeLines) - 1; i >= 0; i-- {
		for afterIndex := len(afterLines) - 1; afterIndex >= 0; afterIndex-- {
			if beforeLines[i] == afterLines[afterIndex] {
				commonLengths[i][afterIndex] = commonLengths[i+1][afterIndex+1] + 1
			} else {
				commonLengths[i][afterIndex] = max(commonLengths[i+1][afterIndex], commonLengths[i][afterIndex+1])
			}
		}
	}
	type line struct {
		marker byte
		text   string
	}
	var edits []line
	beforeIndex, afterIndex := 0, 0
	for beforeIndex < len(beforeLines) || afterIndex < len(afterLines) {
		switch {
		case beforeIndex < len(beforeLines) && afterIndex < len(afterLines) && beforeLines[beforeIndex] == afterLines[afterIndex]:
			edits = append(edits, line{' ', beforeLines[beforeIndex]})
			beforeIndex++
			afterIndex++
		case beforeIndex < len(beforeLines) && (afterIndex == len(afterLines) || commonLengths[beforeIndex+1][afterIndex] >= commonLengths[beforeIndex][afterIndex+1]):
			edits = append(edits, line{'-', beforeLines[beforeIndex]})
			beforeIndex++
		default:
			edits = append(edits, line{'+', afterLines[afterIndex]})
			afterIndex++
		}
	}
	const context = 2
	var out strings.Builder
	last := -1
	for position, edit := range edits {
		if edit.marker == ' ' {
			near := false
			for offset := -context; offset <= context; offset++ {
				if position+offset >= 0 && position+offset < len(edits) && edits[position+offset].marker != ' ' {
					near = true
				}
			}
			if !near {
				continue
			}
		}
		if last >= 0 && position > last+1 {
			out.WriteString("…\n")
		}
		out.WriteByte(edit.marker)
		out.WriteByte(' ')
		out.WriteString(edit.text)
		out.WriteByte('\n')
		last = position
	}
	return out.String()
}

func lines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
