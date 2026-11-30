package runtime

import "testing"

// Probe: the exact expectations of the failing intl402/NumberFormat test262 files, pinned here so
// the whole matrix can be checked in seconds without the corpus.
func TestZZNFCLDRProbe(t *testing.T) {
	cases := []struct{ src, want string }{
		// compact en-US (notation-compact-en-US.js)
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(987654321)`, "988M"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(98765432)`, "99M"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(98765)`, "99K"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(9876)`, "9.9K"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(159)`, "159"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(15.9)`, "16"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(1.59)`, "1.6"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(0.159)`, "0.16"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(0.00159)`, "0.0016"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"short"}).format(-Infinity)`, "-∞"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"long"}).format(987654321)`, "988 million"},
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"long"}).format(9876)`, "9.9 thousand"},
		// compact de-DE (notation-compact-de-DE.js)
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"short"}).format(987654321)`, "988 Mio."},
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"short"}).format(98765)`, "98.765"},
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"short"}).format(9876)`, "9876"},
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"short"}).format(1.59)`, "1,6"},
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"long"}).format(987654321)`, "988 Millionen"},
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"long"}).format(9876)`, "9,9 Tausend"},
		// compact ja/ko/zh-TW
		{`new Intl.NumberFormat("ja-JP",{notation:"compact",compactDisplay:"short"}).format(987654321)`, "9.9億"},
		{`new Intl.NumberFormat("ja-JP",{notation:"compact",compactDisplay:"short"}).format(98765432)`, "9877万"},
		{`new Intl.NumberFormat("ja-JP",{notation:"compact",compactDisplay:"short"}).format(9876)`, "9876"},
		{`new Intl.NumberFormat("ko-KR",{notation:"compact",compactDisplay:"short"}).format(9876)`, "9.9천"},
		{`new Intl.NumberFormat("zh-TW",{notation:"compact",compactDisplay:"short"}).format(98765432)`, "9877萬"},
		{`new Intl.NumberFormat("zh-TW",{notation:"compact",compactDisplay:"long"}).format(98765)`, "9.9萬"},
		// useGrouping-extended (format halves)
		{`new Intl.NumberFormat('en-US',{useGrouping:'min2'}).format(1000)`, "1000"},
		{`new Intl.NumberFormat('en-US',{useGrouping:'min2'}).format(10000)`, "10,000"},
		{`new Intl.NumberFormat('en-IN',{useGrouping:'min2'}).format(100000)`, "1,00,000"},
		{`new Intl.NumberFormat('en-IN',{notation:'compact'}).format(100000)`, "1L"},
		{`new Intl.NumberFormat('de-DE',{notation:'compact'}).format(1000)`, "1000"},
		{`new Intl.NumberFormat('de-DE',{notation:'compact'}).format(10000)`, "10.000"},
		{`new Intl.NumberFormat('en-US',{notation:'compact'}).format(1000)`, "1K"},
		// useGrouping option resolution (test-option-useGrouping*.js)
		{`String(new Intl.NumberFormat(undefined,{useGrouping:'true'}).resolvedOptions().useGrouping)`, "auto"},
		{`String(new Intl.NumberFormat(undefined,{useGrouping:0}).resolvedOptions().useGrouping)`, "false"},
		{`String(new Intl.NumberFormat(undefined,{useGrouping:null}).resolvedOptions().useGrouping)`, "false"},
		{`String(new Intl.NumberFormat(undefined,{notation:'compact'}).resolvedOptions().useGrouping)`, "min2"},
		{`String(new Intl.NumberFormat(undefined,{notation:'compact',useGrouping:'true'}).resolvedOptions().useGrouping)`, "min2"},
		{`(()=>{try{new Intl.NumberFormat(undefined,{useGrouping:'MIN2'});return 'no throw'}catch(e){return e.constructor.name}})()`, "RangeError"},
		// currency signDisplay (signDisplay-currency-*.js)
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"auto"}).format(-987)`, "($987.00)"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"always"}).format(0)`, "+$0.00"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"never"}).format(-987)`, "$987.00"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"exceptZero"}).format(-0.0001)`, "$0.00"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"negative"}).format(-987)`, "($987.00)"},
		{`new Intl.NumberFormat("de-DE",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"auto"}).format(-987)`, "-987,00 $"},
		{`new Intl.NumberFormat("de-DE",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"always"}).format(987)`, "+987,00 $"},
		{`new Intl.NumberFormat("ja-JP",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"auto"}).format(-987)`, "($987.00)"},
		{`new Intl.NumberFormat("ko-KR",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"auto"}).format(-987)`, "(US$987.00)"},
		{`new Intl.NumberFormat("zh-TW",{style:"currency",currency:"USD",currencySign:"accounting",signDisplay:"auto"}).format(987)`, "US$987.00"},
		// currencyDisplay code → alphaNextToNumber space
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencyDisplay:"code"}).format(987)`, "USD 987.00"},
		// unit style (unit-*.js)
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"short"}).format(-987)`, "-987 km/h"},
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"narrow"}).format(-987)`, "-987km/h"},
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).format(-987)`, "-987 kilometers per hour"},
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).format(1)`, "1 kilometer per hour"},
		{`new Intl.NumberFormat("de-DE",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).format(-987)`, "-987 Kilometer pro Stunde"},
		{`new Intl.NumberFormat("ja-JP",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).format(-987)`, "時速 -987 キロメートル"},
		{`new Intl.NumberFormat("ko-KR",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).format(-987)`, "시속 -987킬로미터"},
		{`new Intl.NumberFormat("zh-TW",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).format(-987)`, "每小時 -987 公里"},
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"percent"}).format(-123)`, "-123%"},
		// synthesized compound (no precomposed CLDR unit)
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"kilobyte-per-minute",unitDisplay:"short"}).format(3)`, "3 kB/min"},
		// formatRange (formatRange/en-US.js, pt-PT.js)
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",maximumFractionDigits:0}).formatRange(3,5)`, "$3 – $5"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",maximumFractionDigits:0}).formatRange(2.9,3.1)`, "~$3"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",signDisplay:"always"}).formatRange(2.9,3.1)`, "+$2.90–3.10"},
		{`new Intl.NumberFormat("en-US").formatRange("987654321987654321","987654321987654322")`, "987,654,321,987,654,321–987,654,321,987,654,322"},
		{`new Intl.NumberFormat("pt-PT",{style:"currency",currency:"EUR",maximumFractionDigits:0}).formatRange(3,5)`, "3 - 5 €"},
		{`new Intl.NumberFormat("pt-PT",{style:"currency",currency:"EUR",maximumFractionDigits:0}).formatRange(2.9,3.1)`, "~3 €"},
		{`new Intl.NumberFormat("pt-PT",{style:"currency",currency:"EUR",signDisplay:"always"}).formatRange(2.9,3.1)`, "+2,90 - 3,10 €"},
		// formatRangeToParts joined (formatRangeToParts/en-US.js)
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",maximumFractionDigits:0}).formatRangeToParts(3,5).map(p=>p.type+':'+p.value+':'+p.source).join('|')`,
			"currency:$:startRange|integer:3:startRange|literal: – :shared|currency:$:endRange|integer:5:endRange"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",maximumFractionDigits:0}).formatRangeToParts(1,1).map(p=>p.type+':'+p.value+':'+p.source).join('|')`,
			"approximatelySign:~:shared|currency:$:shared|integer:1:shared"},
		// formatToParts spot checks
		{`new Intl.NumberFormat("en-US",{notation:"compact",compactDisplay:"long"}).formatToParts(987654321).map(p=>p.type+':'+p.value).join('|')`,
			"integer:988|literal: |compact:million"},
		{`new Intl.NumberFormat("de-DE",{notation:"compact",compactDisplay:"short"}).formatToParts(987654321).map(p=>p.type+':'+p.value).join('|')`,
			"integer:988|literal: |compact:Mio."},
		{`new Intl.NumberFormat("en-US",{style:"unit",unit:"percent"}).formatToParts(-123).map(p=>p.type+':'+p.value).join('|')`,
			"minusSign:-|integer:123|unit:%"},
		{`new Intl.NumberFormat("ja-JP",{style:"unit",unit:"kilometer-per-hour",unitDisplay:"long"}).formatToParts(-987).map(p=>p.type+':'+p.value).join('|')`,
			"unit:時速|literal: |minusSign:-|integer:987|literal: |unit:キロメートル"},
		{`new Intl.NumberFormat("en-US",{style:"currency",currency:"USD",currencySign:"accounting"}).formatToParts(-987).map(p=>p.type+':'+p.value).join('|')`,
			"literal:(|currency:$|integer:987|decimal:.|fraction:00|literal:)"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
