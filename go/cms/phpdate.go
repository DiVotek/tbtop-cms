package cms

import (
	"strconv"
	"strings"
	"time"
)

// formatPHPDate is t in a PHP date() format, for the translated date
// formats ("M j, Y H:i", "d.m.Y H:i"): the day, month, year and time
// letters; a backslash escapes the next character, any other prints as is.
func formatPHPDate(t time.Time, format string) string {
	var b strings.Builder
	escaped := false
	for _, r := range format {
		if escaped {
			b.WriteRune(r)
			escaped = false

			continue
		}
		switch r {
		case '\\':
			escaped = true
		case 'd':
			b.WriteString(t.Format("02"))
		case 'j':
			b.WriteString(strconv.Itoa(t.Day()))
		case 'D':
			b.WriteString(t.Format("Mon"))
		case 'l':
			b.WriteString(t.Format("Monday"))
		case 'm':
			b.WriteString(t.Format("01"))
		case 'n':
			b.WriteString(strconv.Itoa(int(t.Month())))
		case 'M':
			b.WriteString(t.Format("Jan"))
		case 'F':
			b.WriteString(t.Format("January"))
		case 'Y':
			b.WriteString(strconv.Itoa(t.Year()))
		case 'y':
			b.WriteString(t.Format("06"))
		case 'H':
			b.WriteString(t.Format("15"))
		case 'G':
			b.WriteString(strconv.Itoa(t.Hour()))
		case 'h':
			b.WriteString(t.Format("03"))
		case 'g':
			b.WriteString(t.Format("3"))
		case 'i':
			b.WriteString(t.Format("04"))
		case 's':
			b.WriteString(t.Format("05"))
		case 'A':
			b.WriteString(t.Format("PM"))
		case 'a':
			b.WriteString(t.Format("pm"))
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}
