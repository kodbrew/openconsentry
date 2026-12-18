package placeholder

import (
	"strconv"
	"strings"
)

// The tables of format version 1. They are never changed: a rendered text
// is evidence, and it must render again to the same bytes. A new rule needs
// a new format version.

// currencyDecimals is the number of minor-unit digits per ISO 4217 currency.
var currencyDecimals = map[string]int{
	"AED": 2, "AUD": 2, "BHD": 3, "CAD": 2, "CHF": 2, "CNY": 2, "CZK": 2, "DKK": 2, "EUR": 2, "GBP": 2,
	"HUF": 2, "JPY": 0, "KWD": 3, "NOK": 2, "NZD": 2, "PLN": 2, "SAR": 2, "SEK": 2, "TRY": 2, "USD": 2,
}

// numberFormat says how one language writes numbers.
type numberFormat struct {
	group, decimal string
}

var numberFormats = map[string]numberFormat{
	"tr": {group: ".", decimal: ","},
	"en": {group: ",", decimal: "."},
}

// trCurrencySymbol is how Turkish texts write a currency after the amount;
// a currency not listed is written with its ISO code.
var trCurrencySymbol = map[string]string{"TRY": "TL"}

var monthNames = map[string][12]string{
	"tr": {"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"},
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November",
		"December"},
}

// groupDigits writes the non-negative decimal digits with sep between groups
// of three: 1490 -> 1.490.
func groupDigits(digits, sep string) string {
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	head := len(digits) % 3
	if head > 0 {
		b.WriteString(digits[:head])
	}
	for i := head; i < len(digits); i += 3 {
		if b.Len() > 0 {
			b.WriteString(sep)
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// formatInteger: tr 1.490, en 1,490; a negative number starts with "-".
func formatInteger(n int64, lang string) string {
	nf := numberFormats[lang]
	if n < 0 {
		return "-" + groupDigits(strconv.FormatInt(-n, 10), nf.group)
	}
	return groupDigits(strconv.FormatInt(n, 10), nf.group)
}

// formatMoney: tr "1.490,00 TL", en "TRY 1,490.00". minor is never negative.
func formatMoney(minor int64, currency, lang string) string {
	nf := numberFormats[lang]
	dec := currencyDecimals[currency]
	digits := strconv.FormatInt(minor, 10)
	if len(digits) <= dec {
		digits = strings.Repeat("0", dec-len(digits)+1) + digits
	}
	amount := groupDigits(digits[:len(digits)-dec], nf.group)
	if dec > 0 {
		amount += nf.decimal + digits[len(digits)-dec:]
	}
	if lang == "tr" {
		sym, ok := trCurrencySymbol[currency]
		if !ok {
			sym = currency
		}
		return amount + " " + sym
	}
	return currency + " " + amount
}

// formatDate: long is "10 Aralık 2026" / "10 December 2026", iso "2026-12-10".
func formatDate(year, month, day int, display, lang string) string {
	if display == DisplayISO {
		return pad(year, 4) + "-" + pad(month, 2) + "-" + pad(day, 2)
	}
	return strconv.Itoa(day) + " " + monthNames[lang][month-1] + " " + strconv.Itoa(year)
}

func pad(n, width int) string {
	s := strconv.Itoa(n)
	if len(s) < width {
		s = strings.Repeat("0", width-len(s)) + s
	}
	return s
}
