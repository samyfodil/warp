package runtime

import (
	"fmt"
	"testing"
)

// A bundle that fails to parse looks up as an empty one, which would hide every name in it.
func TestICUBundlesParse(t *testing.T) {
	for _, tree := range []*icuTree{icuLocales, icuZones, icuRegions} {
		texts := tree.text()
		if len(texts) == 0 {
			t.Fatalf("%s: no bundles", tree.key)
		}
		for name, text := range texts {
			if _, ok := icuParse(text); !ok {
				t.Errorf("%s bundle %s does not parse", tree.key, name)
			}
		}
	}
}

// Pattern numbering overrides (hebr, jpanyear, hanidays) and numbering systems in date fields, as
// Node 26 (ICU 78.3) renders them.
func TestDateTimeFormatNumberingOverrides(t *testing.T) {
	cases := []struct {
		locale, opts string
		at           int64
		want         string
	}{
		{"he-u-ca-hebrew", `{"dateStyle":"long","timeZone":"UTC"}`, 1768478400000, "כ״ו בטבת תשפ״ו"},
		{"he-u-ca-hebrew", `{"dateStyle":"full","timeZone":"UTC"}`, 1788350400000, "יום רביעי, כ׳ באלול תשפ״ו"},
		{"he-u-ca-hebrew", `{"year":"numeric","timeZone":"UTC"}`, 1768478400000, "5786"},
		{"ja-u-ca-japanese", `{"dateStyle":"full","timeZone":"UTC"}`, 1556712000000, "令和元年5月1日水曜日"},
		{"ja-u-ca-japanese", `{"dateStyle":"long","timeZone":"UTC"}`, 1768478400000, "令和8年1月15日"},
		{"ja-u-ca-japanese", `{"era":"long","year":"numeric","timeZone":"UTC"}`, 1556712000000, "令和元年"},
		{"ja-u-ca-japanese", `{"dateStyle":"short","timeZone":"UTC"}`, 1556712000000, "R1/5/1"},
		{"zh-u-ca-chinese", `{"dateStyle":"full","timeZone":"UTC"}`, 1768478400000, "2025乙巳年十一月廿七星期四"},
		{"zh-u-ca-chinese", `{"dateStyle":"long","timeZone":"UTC"}`, 1788350400000, "2026丙午年七月廿一"},
		{"zh-Hant-u-ca-chinese", `{"dateStyle":"full","timeZone":"UTC"}`, 1768478400000, "2025乙巳年冬月廿七 星期四"},
		{"ko-u-ca-dangi", `{"dateStyle":"full","timeZone":"UTC"}`, 1768478400000, "을사년 11월 27일 목요일"},
		{"zh-u-nu-hanidec", `{"dateStyle":"long","timeZone":"UTC"}`, 1768478400000, "二〇二六年一月一五日"},
		{"zh-u-ca-chinese-nu-hanidec", `{"dateStyle":"short","timeZone":"UTC"}`, 1768478400000, "二〇二五/一一/二七"},
		{"ko", `{"weekday":"short","day":"numeric","timeZone":"UTC"}`, 1768478400000, "15일 (목)"},
	}
	for _, c := range cases {
		src := fmt.Sprintf(`new Intl.DateTimeFormat(%q, %s).format(%d)`, c.locale, c.opts, c.at)
		if got := evalString(t, src); got != c.want {
			t.Errorf("%s %s = %q, want %q", c.locale, c.opts, got, c.want)
		}
	}
}

// Day periods as SimpleDateFormat writes them (Node 26): noon only at 12:00 as the pattern shows it
// (12:30 is noon when no minute is shown), never midnight, and each locale's own rule set (es-CO's,
// hi-Latn's, not their language's).
func TestDateTimeFormatDayPeriods(t *testing.T) {
	const h, hm = `{"hour":"numeric","dayPeriod":"%s","timeZone":"UTC"}`, `{"hour":"numeric","minute":"numeric","dayPeriod":"%s","timeZone":"UTC"}`
	cases := []struct {
		locale, opts, width string
		hour, minute        int
		want                string
	}{
		{"en", h, "short", 12, 30, "12 noon"},
		{"en", hm, "short", 12, 30, "12:30 in the afternoon"},
		{"en", hm, "short", 12, 0, "12:00 noon"},
		{"en", h, "short", 0, 0, "12 in the morning"},
		{"en", h, "short", 22, 0, "10 at night"},
		{"es-CO", h, "long", 3, 0, "3 de la mañana"},
		{"es-CO", h, "long", 12, 0, "12 m."},
		{"es-CO", h, "long", 19, 0, "7 de la tarde"},
		{"es", h, "long", 19, 0, "19"},
		{"hi-Latn", h, "short", 3, 0, "3 raat"},
		{"hi-Latn", h, "short", 12, 0, "12 noon"},
		{"am", hm, "long", 12, 0, "ቀትር 12:00"},
		{"am", hm, "long", 12, 30, "ከሰዓት 12:30"},
	}
	for _, c := range cases {
		opts := fmt.Sprintf(c.opts, c.width)
		src := fmt.Sprintf(`new Intl.DateTimeFormat(%q, %s).format(Date.UTC(2026, 0, 1, %d, %d))`, c.locale, opts, c.hour, c.minute)
		if got := evalString(t, src); got != c.want {
			t.Errorf("%s %s at %02d:%02d = %q, want %q", c.locale, opts, c.hour, c.minute, got, c.want)
		}
	}
}

// Fractional seconds follow the seconds with DecimalFormatSymbols' separator for the formatter's
// numbering system (Node 26).
func TestDateTimeFormatFractionalSecondSeparator(t *testing.T) {
	cases := []struct{ locale, want string }{
		{"en", "02:03.456"},
		{"de", "02:03,456"},
		{"ar-EG", "٠٢:٠٣٫٤٥٦"},
		{"en-u-nu-arab", "٠٢:٠٣٫٤٥٦"},
		{"sd", "٠٢:٠٣.٤٥٦"},
		{"fa", "۲:۰۳٫۴۵۶"},
		{"bn", "০২:০৩.৪৫৬"},
	}
	for _, c := range cases {
		src := fmt.Sprintf(`new Intl.DateTimeFormat(%q, {minute: "numeric", second: "numeric", fractionalSecondDigits: 3, timeZone: "UTC"}).format(Date.UTC(2026, 0, 1, 1, 2, 3, 456))`, c.locale)
		if got := evalString(t, src); got != c.want {
			t.Errorf("%s = %q, want %q", c.locale, got, c.want)
		}
	}
}

// Intl.Locale.prototype.getWeekInfo is ICU's week data for the locale's region, as Node 26 reports it.
func TestLocaleGetWeekInfoMatchesICU(t *testing.T) {
	cases := []struct{ locale, want string }{
		{"en-US", `{"firstDay":7,"weekend":[6,7]}`},
		{"en-GB", `{"firstDay":1,"weekend":[6,7]}`},
		{"fr", `{"firstDay":1,"weekend":[6,7]}`},
		{"de", `{"firstDay":1,"weekend":[6,7]}`},
		{"ar-EG", `{"firstDay":6,"weekend":[5,6]}`},
		{"ar-AE", `{"firstDay":1,"weekend":[6,7]}`},
		{"he", `{"firstDay":7,"weekend":[5,6]}`},
		{"fa", `{"firstDay":6,"weekend":[5]}`},
		{"en-IN", `{"firstDay":7,"weekend":[7]}`},
		{"pt-BR", `{"firstDay":7,"weekend":[6,7]}`},
		{"zh", `{"firstDay":1,"weekend":[6,7]}`},
		{"ja", `{"firstDay":7,"weekend":[6,7]}`},
		{"ms", `{"firstDay":1,"weekend":[6,7]}`},
		{"bn", `{"firstDay":7,"weekend":[6,7]}`},
		{"en-MV", `{"firstDay":5,"weekend":[6,7]}`},
		{"und-001", `{"firstDay":1,"weekend":[6,7]}`},
		{"es-419", `{"firstDay":1,"weekend":[6,7]}`},
		{"en-001", `{"firstDay":1,"weekend":[6,7]}`},
		{"pt-PT", `{"firstDay":7,"weekend":[6,7]}`},
		{"ar-SA", `{"firstDay":7,"weekend":[5,6]}`},
		{"dv", `{"firstDay":5,"weekend":[6,7]}`},
	}
	for _, c := range cases {
		if got := evalString(t, fmt.Sprintf(`JSON.stringify(new Intl.Locale(%q).getWeekInfo())`, c.locale)); got != c.want {
			t.Errorf("%s getWeekInfo() = %s, want %s", c.locale, got, c.want)
		}
	}
}
