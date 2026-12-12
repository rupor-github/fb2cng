package strftime

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// posixTimeFmt is the date and time format of the POSIX locale, the one the
// %c conversion stands for. Its year is not padded, as in GNU date.
const posixTimeFmt = "%a %b %e %H:%M:%S %-Y"

// maxWidth caps the field width of a conversion, far wider than any real
// output, so that a huge width cannot exhaust the memory.
const maxWidth = 1 << 20

// spec holds the flags, the width and the colons of a conversion.
type spec struct {
	noPad bool // The - flag, which turns off the padding.
	pad   byte // The _ or 0 flag, the padding character, zero when not given.
	upper bool // The ^ flag.
	swap  bool // The # flag.
	width int  // The field width, zero when not given.
	cols  int  // The colons of the zone offset forms.
}

// Format formats t as the strftime function of the C standard would in the
// POSIX locale, with the conversions of the +format operand of date.
//
// The - _ 0 ^ and # flags and the field width are honored, as are the E and O
// modifiers, which are ignored like in any locale without alternative
// representations. The zone offset forms ignore the flags and the width, and
// an unknown conversion is copied as is.
func Format(format string, t time.Time) string {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			b.WriteByte(format[i])
			continue
		}
		sp, j := parseSpec(format, i+1)
		if j >= len(format) {
			// A trailing '%' or modifier: copy it as is.
			b.WriteString(format[i:])
			break
		}
		s, ok := convert(format[j], sp, t)
		if !ok {
			s = format[i : j+1]
		}
		b.WriteString(s)
		i = j
	}
	return b.String()
}

// parseSpec parses the flags, the width, the modifiers and the colons that
// start at format[i], after a '%', and returns them with the index of the
// conversion specifier.
func parseSpec(format string, i int) (spec, int) {
	var sp spec
	for ; i < len(format) && strings.IndexByte("-_0^#+", format[i]) >= 0; i++ {
		switch format[i] {
		case '-':
			sp.noPad = true
		case '_':
			sp.pad = ' '
		case '0', '+':
			// GNU date pads with zeros for the + flag too.
			sp.pad = '0'
		case '^':
			sp.upper = true
		case '#':
			sp.swap = true
		}
	}
	for ; i < len(format) && '0' <= format[i] && format[i] <= '9'; i++ {
		sp.width = min(sp.width*10+int(format[i]-'0'), maxWidth)
	}
	if i < len(format) && (format[i] == 'E' || format[i] == 'O') {
		i++
	}
	for ; i < len(format) && format[i] == ':' && sp.cols < 3; i++ {
		sp.cols++
	}
	return sp, i
}

// convert returns the string the conversion specifier c stands for, as it
// would be in the POSIX locale, and false when c is not a conversion.
func convert(c byte, sp spec, t time.Time) (string, bool) {
	switch c {
	case 'a':
		return text(c, t.Format("Mon"), sp), true
	case 'A':
		return text(c, t.Format("Monday"), sp), true
	case 'b', 'h':
		return text(c, t.Format("Jan"), sp), true
	case 'B':
		return text(c, t.Format("January"), sp), true
	case 'c':
		return text(c, Format(posixTimeFmt, t), sp), true
	case 'C':
		return number(t.Year()/100, sp, 2, '0'), true
	case 'd':
		return number(t.Day(), sp, 2, '0'), true
	case 'D':
		return text(c, Format("%m/%d/%y", t), sp), true
	case 'e':
		return number(t.Day(), sp, 2, ' '), true
	case 'F':
		return text(c, Format("%Y-%m-%d", t), sp), true
	case 'g':
		year, _ := t.ISOWeek()
		return number(year%100, sp, 2, '0'), true
	case 'G':
		year, _ := t.ISOWeek()
		return number(year, sp, 4, '0'), true
	case 'H':
		return number(t.Hour(), sp, 2, '0'), true
	case 'I':
		return number(hour12(t), sp, 2, '0'), true
	case 'j':
		return number(t.YearDay(), sp, 3, '0'), true
	case 'k':
		return number(t.Hour(), sp, 2, ' '), true
	case 'l':
		return number(hour12(t), sp, 2, ' '), true
	case 'm':
		return number(t.Month(), sp, 2, '0'), true
	case 'M':
		return number(t.Minute(), sp, 2, '0'), true
	case 'n':
		return text(c, "\n", sp), true
	case 'N':
		return fraction(t.Nanosecond(), sp), true
	case 'p':
		return text(c, t.Format("PM"), sp), true
	case 'P':
		return text(c, t.Format("pm"), sp), true
	case 'q':
		return number((int(t.Month())-1)/3+1, sp, 1, '0'), true
	case 'r':
		return text(c, Format("%I:%M:%S %p", t), sp), true
	case 'R':
		return text(c, Format("%H:%M", t), sp), true
	case 'S':
		return number(t.Second(), sp, 2, '0'), true
	case 's':
		return number(t.Unix(), sp, 1, '0'), true
	case 't':
		return text(c, "\t", sp), true
	case 'T':
		return text(c, Format("%H:%M:%S", t), sp), true
	case 'u':
		return number(isoWeekday(t), sp, 1, '0'), true
	case 'U':
		return number(week(t, time.Sunday), sp, 2, '0'), true
	case 'V':
		_, w := t.ISOWeek()
		return number(w, sp, 2, '0'), true
	case 'w':
		return number(t.Weekday(), sp, 1, '0'), true
	case 'W':
		return number(week(t, time.Monday), sp, 2, '0'), true
	case 'x':
		return text(c, Format("%m/%d/%y", t), sp), true
	case 'X':
		return text(c, Format("%H:%M:%S", t), sp), true
	case 'y':
		return number(t.Year()%100, sp, 2, '0'), true
	case 'Y':
		return number(t.Year(), sp, 4, '0'), true
	case 'z':
		return zoneOffset(t, sp.cols), true
	case 'Z':
		return text(c, t.Format("MST"), sp), true
	case '%':
		return "%", true
	}
	return "", false
}

// number returns the decimal digits of n, padded to width with the pad
// character of the conversion, unless the flags and the width of sp say
// otherwise.
func number[N ~int | ~int64](n N, sp spec, width int, pad byte) string {
	return field(strconv.FormatInt(int64(n), 10), sp, width, pad)
}

// text returns the text of the conversion c, with the case flags of sp,
// padded with spaces unless the flags and the width of sp say otherwise.
func text(c byte, s string, sp spec) string {
	return field(fold(c, s, sp), sp, 0, ' ')
}

// fold applies the ^ and # flags to the text of the conversion c. The #
// flag swaps the default case, which is lowercase for %p and %Z and
// uppercase for the day and month names.
func fold(c byte, s string, sp spec) string {
	switch {
	case sp.upper && c != 'P':
		return strings.ToUpper(s)
	case sp.swap && (c == 'p' || c == 'Z'):
		return strings.ToLower(s)
	case sp.swap && strings.IndexByte("aAbBh", c) >= 0:
		return strings.ToUpper(s)
	}
	return s
}

// field pads s to the width of sp, or to width when sp has none, with the
// pad character of sp, or with pad when it has none. The zeros go after the
// sign of a negative number.
func field(s string, sp spec, width int, pad byte) string {
	if sp.noPad {
		return s
	}
	if sp.width > 0 {
		width = sp.width
	}
	if sp.pad != 0 {
		pad = sp.pad
	}
	if len(s) >= width {
		return s
	}
	if pad == '0' && strings.HasPrefix(s, "-") {
		return "-" + strings.Repeat("0", width-len(s)) + s[1:]
	}
	return strings.Repeat(string(pad), width-len(s)) + s
}

// fraction returns the leading digits of the nanoseconds ns. The width of sp
// gives their count: the nine digits of %N by default, and past nine the
// digits are completed with zeros. The _ flag, and the - flag with a width,
// drop the trailing zeros instead, as GNU date does.
func fraction(ns int, sp spec) string {
	n := 9
	if sp.width > 0 {
		n = sp.width
	}
	digits := fmt.Sprintf("%09d", ns)
	if sp.pad == ' ' || sp.noPad && sp.width > 0 {
		digits = strings.TrimRight(digits, "0")
		if digits == "" {
			digits = "0"
		}
		digits = digits[:min(len(digits), n)]
		if sp.noPad {
			return digits
		}
		return digits + strings.Repeat(" ", max(n-len(digits), 0))
	}
	if n <= 9 {
		return digits[:n]
	}
	return digits + strings.Repeat("0", n-9)
}

// zoneOffset returns the numeric time zone offset of t, with the number of
// colons the GNU %:z, %::z and %:::z forms carry: "-0700", "-07:00",
// "-07:00:00", and with three of them the minimum precision, dropping the
// parts which are zero.
func zoneOffset(t time.Time, cols int) string {
	_, off := t.Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	h, m, s := off/3600, off%3600/60, off%60
	switch {
	case cols == 1:
		return fmt.Sprintf("%s%02d:%02d", sign, h, m)
	case cols == 2:
		return fmt.Sprintf("%s%02d:%02d:%02d", sign, h, m, s)
	case cols == 3:
		switch {
		case m == 0:
			return fmt.Sprintf("%s%02d", sign, h)
		case s == 0:
			return fmt.Sprintf("%s%02d:%02d", sign, h, m)
		default:
			return fmt.Sprintf("%s%02d:%02d:%02d", sign, h, m, s)
		}
	default:
		return fmt.Sprintf("%s%02d%02d", sign, h, m)
	}
}

// week returns the week number of the year of t, with the weeks starting on
// firstDay and the days before the first one of them counted as week 00.
func week(t time.Time, firstDay time.Weekday) int {
	wday := (int(t.Weekday()) - int(firstDay) + 7) % 7
	return (t.YearDay() - 1 + 7 - wday) / 7
}

func hour12(t time.Time) int {
	h := t.Hour() % 12
	if h == 0 {
		return 12
	}
	return h
}

func isoWeekday(t time.Time) int {
	return (int(t.Weekday())+6)%7 + 1
}
