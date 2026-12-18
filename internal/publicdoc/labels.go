package publicdoc

import (
	"strconv"
	"time"
)

// labels are the page's own words, in the language of the text shown.
// Languages without a translation use English.
type labels struct {
	Version        string
	Effective      string
	EffectiveSince string
	Current        string
	History        string
	HistoryHint    string
	Earlier        string
	ReadCurrent    string
	Language       string
	PublishedBy    string
	PrintedFrom    string
	Placeholders   string
	months         [12]string
}

var english = labels{
	Version:        "Version",
	Effective:      "Effective",
	EffectiveSince: "In effect since",
	Current:        "Current",
	History:        "Version history",
	HistoryHint:    "Every version that has taken effect. Each one stays readable at its own address.",
	Earlier:        "You are reading an earlier version of this document. It is no longer in effect.",
	ReadCurrent:    "Read the current version",
	Language:       "Language",
	PublishedBy:    "Published by",
	PrintedFrom:    "Printed from",
	Placeholders:   "Words in [brackets] are filled in for each customer, such as a price or a date, when the document is shown to them.",
	months: [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September",
		"October", "November", "December"},
}

var turkish = labels{
	Version:        "Sürüm",
	Effective:      "Yürürlük",
	EffectiveSince: "Yürürlük tarihi",
	Current:        "Güncel",
	History:        "Sürüm geçmişi",
	HistoryHint:    "Yürürlüğe girmiş bütün sürümler. Her biri kendi adresinde okunabilir kalır.",
	Earlier:        "Bu belgenin önceki bir sürümünü okuyorsunuz. Bu sürüm artık yürürlükte değil.",
	ReadCurrent:    "Güncel sürümü okuyun",
	Language:       "Dil",
	PublishedBy:    "Yayımlayan",
	PrintedFrom:    "Kaynak",
	Placeholders:   "[Köşeli parantez] içindeki yerler, fiyat ya da tarih gibi, belge her müşteriye gösterilirken onun için doldurulur.",
	months: [12]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül",
		"Ekim", "Kasım", "Aralık"},
}

func labelsFor(lang string) labels {
	if lang == "tr" {
		return turkish
	}
	return english
}

// date writes a UTC date as "16 December 2026" (in Turkish "16 Aralık 2026").
func (l labels) date(t time.Time) string {
	t = t.UTC()
	return strconv.Itoa(t.Day()) + " " + l.months[t.Month()-1] + " " + strconv.Itoa(t.Year())
}

// languageNames are the languages a workspace may publish in, each in its own
// language, as the language switch shows them.
var languageNames = map[string]string{
	"tr": "Türkçe", "en": "English", "de": "Deutsch", "fr": "Français", "es": "Español", "it": "Italiano",
	"pt": "Português", "nl": "Nederlands", "ru": "Русский", "uk": "Українська", "pl": "Polski", "cs": "Čeština",
	"sk": "Slovenčina", "hu": "Magyar", "ro": "Română", "bg": "Български", "el": "Ελληνικά", "sr": "Српски",
	"hr": "Hrvatski", "bs": "Bosanski", "sl": "Slovenščina", "sq": "Shqip", "sv": "Svenska", "da": "Dansk",
	"no": "Norsk", "fi": "Suomi", "et": "Eesti", "lv": "Latviešu", "lt": "Lietuvių", "ar": "العربية", "fa": "فارسی",
	"he": "עברית", "ku": "Kurdî", "az": "Azərbaycanca", "ka": "ქართული", "kk": "Қазақша", "uz": "Oʻzbekcha",
	"zh": "中文", "ja": "日本語", "ko": "한국어", "hi": "हिन्दी", "id": "Bahasa Indonesia", "ms": "Bahasa Melayu",
	"th": "ไทย", "vi": "Tiếng Việt",
}

func languageName(code string) string {
	if n, ok := languageNames[code]; ok {
		return n
	}
	return code
}
