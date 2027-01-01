package render

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed texts.json
var translations []byte

type language struct {
	Texts       map[string]string `json:"texts"`
	Months      []string          `json:"months"`
	ShortMonths []string          `json:"shortMonths"`
	Days        []string          `json:"days"`
}

var languages = func() map[string]language {
	var all map[string]language
	if err := json.Unmarshal(translations, &all); err != nil {
		panic(err)
	}
	english := language{}
	for month := time.January; month <= time.December; month++ {
		english.Months = append(english.Months, month.String())
		english.ShortMonths = append(english.ShortMonths, month.String()[:3])
	}
	for day := time.Sunday; day <= time.Saturday; day++ {
		english.Days = append(english.Days, day.String()[:3])
	}
	all["en"] = english
	return all
}()

// Languages lists the codes of all languages.
func Languages() []string {
	var codes []string
	for code := range languages {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes
}

// findLanguage accepts "de", "de-AT" and "de_AT", and falls back to English.
func findLanguage(code string) language {
	code = strings.ReplaceAll(strings.ToLower(code), "_", "-")
	short, _, _ := strings.Cut(code, "-")
	switch {
	case code == "zh" || code == "zh-hans":
		code = "zh-cn"
	case code == "zh-hk" || code == "zh-hant":
		code = "zh-tw"
	case short == "pt":
		code = "pt-br"
	}
	for _, wanted := range []string{code, short} {
		for name, found := range languages {
			if strings.EqualFold(name, wanted) {
				return found
			}
		}
	}
	return languages["en"]
}

// Dates in sentences, where the configuration does not say how.
var dateFormats = map[string]string{"en": "F j, Y", "zh": "Y年n月j日", "ja": "Y年n月j日", "ko": "Y년 n월 j일", "de": "j. F Y"}

func dateFormat(code string) string {
	short, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(code), "_", "-"), "-")
	if short == "" {
		short = "en"
	}
	if format, ok := dateFormats[short]; ok {
		return format
	}
	return "j F Y"
}

func (l language) text(english string) string {
	if text := l.Texts[english]; text != "" {
		return text
	}
	return english
}

// Text translates a text of a page.
func Text(code, english string) string { return findLanguage(code).text(english) }

// format writes a date with the letters that PHP and WordPress use.
func (l language) format(layout string, date time.Time) string {
	var out strings.Builder
	hour := (date.Hour()+11)%12 + 1
	pad := func(number int) string {
		if number < 10 {
			return "0" + strconv.Itoa(number)
		}
		return strconv.Itoa(number)
	}
	letters := []rune(layout)
	for i := 0; i < len(letters); i++ {
		switch letters[i] {
		case 'Y':
			out.WriteString(strconv.Itoa(date.Year()))
		case 'y':
			out.WriteString(pad(date.Year() % 100))
		case 'm':
			out.WriteString(pad(int(date.Month())))
		case 'n':
			out.WriteString(strconv.Itoa(int(date.Month())))
		case 'd':
			out.WriteString(pad(date.Day()))
		case 'j':
			out.WriteString(strconv.Itoa(date.Day()))
		case 'F':
			out.WriteString(l.Months[date.Month()-1])
		case 'M':
			out.WriteString(l.ShortMonths[date.Month()-1])
		case 'D':
			out.WriteString(l.Days[date.Weekday()])
		case 'H':
			out.WriteString(pad(date.Hour()))
		case 'G':
			out.WriteString(strconv.Itoa(date.Hour()))
		case 'h':
			out.WriteString(pad(hour))
		case 'g':
			out.WriteString(strconv.Itoa(hour))
		case 'i':
			out.WriteString(pad(date.Minute()))
		case 's':
			out.WriteString(pad(date.Second()))
		case 'a':
			out.WriteString(strings.ToLower(date.Format("PM")))
		case 'A':
			out.WriteString(date.Format("PM"))
		case '\\':
			i++
			if i < len(letters) {
				out.WriteRune(letters[i])
			}
		default:
			out.WriteRune(letters[i])
		}
	}
	return out.String()
}

// ParseDate reads a date as Notion writes it. Dates without a time are the same day everywhere.
func ParseDate(text string, zone *time.Location) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", time.DateOnly} {
		if date, err := time.ParseInLocation(layout, text, zone); err == nil {
			return date.In(zone), true
		}
	}
	return time.Time{}, false
}

func midnight(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
}

func daysBetween(from, to time.Time) int {
	day := func(date time.Time) time.Time {
		return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	}
	days := int(day(to).Sub(day(from)).Hours() / 24)
	return max(days, -days)
}
