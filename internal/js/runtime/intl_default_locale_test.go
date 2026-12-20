package runtime

import (
	"os"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
)

// withLocaleEnv runs f with the locale variables of the real environment set as env lists them
// ("LANG=de_DE LC_MESSAGES=fr_FR") and the others unset, testHost a host of that environment whose
// system names no locale of its own (so Windows reads it too).
func withLocaleEnv(t *testing.T, env string, f func()) {
	t.Helper()
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	for _, kv := range strings.Fields(env) {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	testHost = &hostos.Host{FS: hostos.NoHost{}, Env: hostos.Real().Env, Proc: hostos.NoHost{}}
	defer func() { testHost = nil }()
	f()
}

// DefaultLocale is the locale V8 takes from ICU: the first of LC_ALL, LC_MESSAGES and LANG set,
// read as ICU's platform layer and uloc_toLanguageTag read it. Every want is node 23.11's
// navigator.language under that environment.
func TestDefaultLocaleFromEnvironment(t *testing.T) {
	for _, c := range []struct{ env, want string }{
		{"", "en-US"},
		{"LANG=de_DE.UTF-8", "de-DE"},
		{"LANG=C.UTF-8", "en-US"},
		{"LANG=C", "en-US"},
		{"LANG=POSIX", "en-US"},
		{"LANG=c", "en-US"},
		{"LANG=", "und"},
		{"LC_ALL= LANG=de_DE", "und"},
		{"LC_MESSAGES=fr_FR LANG=de_DE", "fr-FR"},
		{"LC_ALL=it_IT LC_MESSAGES=fr_FR", "it-IT"},
		{"LC_CTYPE=fr_FR", "en-US"},
		{"LANG=en_GB", "en-GB"},
		{"LANG=de-DE", "de-DE"},
		{"LANG=EN_us", "en-US"},
		{"LANG=en_US_POSIX", "en-US"},
		{"LANG=en_us_posix.UTF-8", "en-US"},
		{"LANG=en__POSIX", "en-u-va-posix"},
		{"LANG=de_DE_POSIX", "de-DE-u-va-posix"},
		{"LANG=C@x", "en-US-posix-x-lvariant-x"},
		{"LANG=de_DE.UTF-8@euro", "de-DE-x-lvariant-euro"},
		{"LANG=de_DE@euro.UTF-8", "de-DE-x-lvariant-euro"},
		{"LANG=de_DE.UTF-8.x@a@b", "de-DE-x-lvariant-b"},
		{"LANG=de@euro", "de-x-lvariant-euro"},
		{"LANG=de@", "de"},
		{"LANG=sr_RS@latin", "sr-RS-latin"},
		{"LANG=ca_ES@valencia", "ca-ES-valencia"},
		{"LANG=zh_CN@pinyin", "zh-CN-pinyin"},
		{"LANG=no@nynorsk", "no-x-lvariant-ny"},
		{"LANG=nb_NO@nynorsk", "nb-NO-x-lvariant-ny"},
		{"LANG=no_NO_NY", "no-NO-x-lvariant-ny"},
		{"LANG=en_US@calendar=buddhist", "en-US"},
		{"LANG=de_DE_1901", "de-DE-1901"},
		{"LANG=de_DE_euro_1901", "de-DE-x-lvariant-euro-1901"},
		{"LANG=de_DE_1901_euro", "de-DE-1901-x-lvariant-euro"},
		{"LANG=de_DE_abcdefghi", "de-DE"},
		{"LANG=en_GB_oxendict", "en-GB-oxendict"},
		{"LANG=de_D", "de-x-lvariant-d"},
		{"LANG=sr_Latn_RS", "sr-Latn-RS"},
		{"LANG=zh_Hans_CN.UTF-8", "zh-Hans-CN"},
		{"LANG=de_latn_de", "de-Latn-DE"},
		{"LANG=de_DEUX", "de-Deux"},
		{"LANG=xx_YY", "xx-YY"},
		{"LANG=tlh", "tlh"},
		{"LANG=abcd", "abcd"},
		{"LANG=abcdefghi", "und"},
		{"LANG=x", "und"},
		{"LANG=x_foo", "und-x-foo"},
		{"LANG=1234", "und"},
		{"LANG=de;x", "und"},
		{"LANG=root", "und"},
		{"LANG=_DE", "und-DE"},
		{"LANG=iw_IL", "he-IL"},
		{"LANG=in_ID", "id-ID"},
		{"LANG=mo", "ro"},
		{"LANG=ji", "yi"},
		{"LANG=sh", "sh"},
		{"LANG=deu_DEU", "de-DE"},
		{"LANG=eng", "en"},
		{"LANG=en_USA", "en-US"},
		{"LANG=en_840", "en-840"},
		{"LANG=de_12", "de"},
		{"LANG=de_DD", "de-DE"},
		{"LANG=en_UK", "en-UK"},
		{"LANG=sr_CS", "sr-CS"},
	} {
		withLocaleEnv(t, c.env, func() {
			if got := defaultLocaleTag(testHost.LocaleID()); got != c.want {
				t.Errorf("%q: got %q, want %q", c.env, got, c.want)
			}
		})
	}
}

// Each service falls back to the default locale, reports it as it is even with no data of its own
// for it, and formats with the data its language has, else the root's. Every want is node 26.15's.
func TestDefaultLocaleIntl(t *testing.T) {
	const src = `[Intl.NumberFormat().resolvedOptions().locale, Intl.DateTimeFormat().resolvedOptions().locale,
		new Intl.PluralRules().resolvedOptions().locale, new Intl.Collator().resolvedOptions().locale,
		(1234.5).toLocaleString(), new Date(0).toLocaleDateString(undefined, { timeZone: "UTC" }),
		new Intl.RelativeTimeFormat().format(-1, "day"), new Intl.ListFormat().format(["a", "b"]),
		new Intl.DisplayNames(undefined, { type: "region" }).of("US"),
		["b", "a", "ä", "z"].sort(new Intl.Collator().compare).join(""), new Intl.PluralRules().select(2)].join("|")`
	for _, c := range []struct{ env, want string }{
		{"", "en-US|en-US|en-US|en-US|1,234.5|1/1/1970|1 day ago|a and b|United States|a\u00e4bz|other"},
		{"LANG=C.UTF-8", "en-US|en-US|en-US|en-US|1,234.5|1/1/1970|1 day ago|a and b|United States|a\u00e4bz|other"},
		{"LANG=de_DE.UTF-8", "de-DE|de-DE|de-DE|de-DE|1.234,5|1.1.1970|vor 1 Tag|a und b|Vereinigte Staaten|a\u00e4bz|other"},
		{"LC_MESSAGES=it_IT LANG=de_DE", "it-IT|it-IT|it-IT|it-IT|1234,5|01/01/1970|1 giorno fa|a e b|Stati Uniti|a\u00e4bz|other"},
		{"LC_MESSAGES=fr_FR LANG=de_DE", "fr-FR|fr-FR|fr-FR|fr-FR|1\u202f234,5|01/01/1970|il y a 1 jour|a et b|\u00c9tats-Unis|a\u00e4bz|other"},
		{"LANG=en_GB.UTF-8", "en-GB|en-GB|en-GB|en-GB|1,234.5|01/01/1970|1 day ago|a and b|United States|a\u00e4bz|other"},
		{"LANG=de_DE@euro", "de-DE-x-lvariant-euro|de-DE-x-lvariant-euro|de-DE-x-lvariant-euro|de-DE-x-lvariant-euro|1.234,5|1.1.1970|vor 1 Tag|a und b|Vereinigte Staaten|a\u00e4bz|other"},
		{"LANG=ja_JP.UTF-8", "ja-JP|ja-JP|ja-JP|ja-JP|1,234.5|1970/1/1|1 \u65e5\u524d|a\u3001b|\u30a2\u30e1\u30ea\u30ab\u5408\u8846\u56fd|a\u00e4bz|other"},
		{"LANG=sv_SE", "sv-SE|sv-SE|sv-SE|sv-SE|1\u00a0234,5|1970-01-01|f\u00f6r 1 dag sedan|a och b|USA|abz\u00e4|other"},
		{"LANG=ar_EG", "ar-EG|ar-EG|ar-EG|ar-EG|\u0661\u066c\u0662\u0663\u0664\u066b\u0665|\u0661\u200f/\u0661\u200f/\u0661\u0669\u0667\u0660|\u0642\u0628\u0644 \u064a\u0648\u0645 \u0648\u0627\u062d\u062f|a \u0648b|\u0627\u0644\u0648\u0644\u0627\u064a\u0627\u062a \u0627\u0644\u0645\u062a\u062d\u062f\u0629|a\u00e4bz|two"},
		{"LANG=xx_YY", "xx-YY|xx-YY|xx-YY|xx-YY|1,234.5|1970-01-01|-1 d|a, b|US|a\u00e4bz|other"},
		{"LANG=", "und|und|und|und|1,234.5|1970-01-01|-1 d|a, b|US|a\u00e4bz|other"},
	} {
		withLocaleEnv(t, c.env, func() {
			if got := evalStr(t, src); got != c.want {
				t.Errorf("%q:\ngot  %+q\nwant %+q", c.env, got, c.want)
			}
		})
	}
}
