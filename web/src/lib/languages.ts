// Languages a workspace can publish documents in: ISO 639-1 codes with their
// names in each panel language and in the language itself.

export interface Language {
  code: string
  en: string
  tr: string
  /** The language's name for itself, used as a search alias. */
  native: string
}

export const LANGUAGES: Language[] = [
  { code: 'tr', en: 'Turkish', tr: 'Türkçe', native: 'Türkçe' },
  { code: 'en', en: 'English', tr: 'İngilizce', native: 'English' },
  { code: 'de', en: 'German', tr: 'Almanca', native: 'Deutsch' },
  { code: 'fr', en: 'French', tr: 'Fransızca', native: 'Français' },
  { code: 'es', en: 'Spanish', tr: 'İspanyolca', native: 'Español' },
  { code: 'it', en: 'Italian', tr: 'İtalyanca', native: 'Italiano' },
  { code: 'pt', en: 'Portuguese', tr: 'Portekizce', native: 'Português' },
  { code: 'nl', en: 'Dutch', tr: 'Hollandaca', native: 'Nederlands' },
  { code: 'ru', en: 'Russian', tr: 'Rusça', native: 'Русский' },
  { code: 'uk', en: 'Ukrainian', tr: 'Ukraynaca', native: 'Українська' },
  { code: 'pl', en: 'Polish', tr: 'Lehçe', native: 'Polski' },
  { code: 'cs', en: 'Czech', tr: 'Çekçe', native: 'Čeština' },
  { code: 'sk', en: 'Slovak', tr: 'Slovakça', native: 'Slovenčina' },
  { code: 'hu', en: 'Hungarian', tr: 'Macarca', native: 'Magyar' },
  { code: 'ro', en: 'Romanian', tr: 'Rumence', native: 'Română' },
  { code: 'bg', en: 'Bulgarian', tr: 'Bulgarca', native: 'Български' },
  { code: 'el', en: 'Greek', tr: 'Yunanca', native: 'Ελληνικά' },
  { code: 'sr', en: 'Serbian', tr: 'Sırpça', native: 'Српски' },
  { code: 'hr', en: 'Croatian', tr: 'Hırvatça', native: 'Hrvatski' },
  { code: 'bs', en: 'Bosnian', tr: 'Boşnakça', native: 'Bosanski' },
  { code: 'sl', en: 'Slovenian', tr: 'Slovence', native: 'Slovenščina' },
  { code: 'sq', en: 'Albanian', tr: 'Arnavutça', native: 'Shqip' },
  { code: 'sv', en: 'Swedish', tr: 'İsveççe', native: 'Svenska' },
  { code: 'da', en: 'Danish', tr: 'Danca', native: 'Dansk' },
  { code: 'no', en: 'Norwegian', tr: 'Norveççe', native: 'Norsk' },
  { code: 'fi', en: 'Finnish', tr: 'Fince', native: 'Suomi' },
  { code: 'et', en: 'Estonian', tr: 'Estonca', native: 'Eesti' },
  { code: 'lv', en: 'Latvian', tr: 'Letonca', native: 'Latviešu' },
  { code: 'lt', en: 'Lithuanian', tr: 'Litvanca', native: 'Lietuvių' },
  { code: 'ar', en: 'Arabic', tr: 'Arapça', native: 'العربية' },
  { code: 'fa', en: 'Persian', tr: 'Farsça', native: 'فارسی' },
  { code: 'he', en: 'Hebrew', tr: 'İbranice', native: 'עברית' },
  { code: 'ku', en: 'Kurdish', tr: 'Kürtçe', native: 'Kurdî' },
  { code: 'az', en: 'Azerbaijani', tr: 'Azerice', native: 'Azərbaycanca' },
  { code: 'ka', en: 'Georgian', tr: 'Gürcüce', native: 'ქართული' },
  { code: 'kk', en: 'Kazakh', tr: 'Kazakça', native: 'Қазақша' },
  { code: 'uz', en: 'Uzbek', tr: 'Özbekçe', native: 'Oʻzbekcha' },
  { code: 'zh', en: 'Chinese', tr: 'Çince', native: '中文' },
  { code: 'ja', en: 'Japanese', tr: 'Japonca', native: '日本語' },
  { code: 'ko', en: 'Korean', tr: 'Korece', native: '한국어' },
  { code: 'hi', en: 'Hindi', tr: 'Hintçe', native: 'हिन्दी' },
  { code: 'id', en: 'Indonesian', tr: 'Endonezce', native: 'Bahasa Indonesia' },
  { code: 'ms', en: 'Malay', tr: 'Malayca', native: 'Bahasa Melayu' },
  { code: 'th', en: 'Thai', tr: 'Tayca', native: 'ไทย' },
  { code: 'vi', en: 'Vietnamese', tr: 'Vietnamca', native: 'Tiếng Việt' },
]

const byCode = new Map(LANGUAGES.map((l) => [l.code, l]))

/** The name of a language in the panel language; unknown codes fall back to the browser, then the code. */
export function languageName(code: string, uiLang: 'en' | 'tr'): string {
  const known = byCode.get(code)
  if (known) return known[uiLang]
  try {
    const name = new Intl.DisplayNames([uiLang], { type: 'language' }).of(code)
    if (name && name !== code) return name
  } catch {
    /* not a valid language tag */
  }
  return code.toUpperCase()
}

/** Turkish and English first, the rest by name in the panel language. */
export function sortedLanguages(uiLang: 'en' | 'tr'): Language[] {
  const [first, second, ...rest] = LANGUAGES
  return [first, second, ...rest.sort((a, b) => a[uiLang].localeCompare(b[uiLang], uiLang))]
}

/** Lower-cases and strips accents so "turk" finds "Türkçe" and "ingi" finds "İngilizce". */
export function foldForSearch(s: string): string {
  return s
    .toLocaleLowerCase('tr')
    .replace(/ı/g, 'i')
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
}

export function matchesLanguage(l: Language, query: string): boolean {
  const q = foldForSearch(query.trim())
  if (!q) return true
  return [l.code, l.en, l.tr, l.native].some((s) => foldForSearch(s).includes(q))
}
