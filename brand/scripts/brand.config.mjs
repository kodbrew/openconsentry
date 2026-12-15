// brand.config.mjs: EVERY brand-specific value of the OpenConsentry kit lives in this file. Everything under lib/
// and test/ is generic (the Kodbrew brand-kit template) and reads from here.
//
// Conventions
// - Units of the mark hooks are grid units (mark: 32 × 32, small mark: its own 16-unit grid).
// - Path data is absolute SVG commands; the mark's strokes are written as filled outlines (openconsentry-mark.mjs).
// - preview.html copy is Turkish (house structure); the kit README is English because the repository is public and
//   English-first. Slogans and social images come in TR and EN.
import { links, LINKS, LINKS_SMALL } from './openconsentry-mark.mjs';

const tr = (v) => String(v).replace('.', ',');

export const BRAND = {
  // ── Identity ────────────────────────────────────────────────────────────────────────────────────────────
  name: 'OpenConsentry',
  slug: 'openconsentry',
  wrongSpellings: ['Open Consentry', 'Openconsentry', 'openConsentry', 'OPENCONSENTRY', 'Open-Consentry'],
  // An open-source project published by Kodbrew. The kit lives in a public repository and must stand on its own,
  // so it names the company but links no file outside the repository (company.endorsement is left out on purpose).
  kind: 'product',
  endorsement: null,
  company: { name: 'Kodbrew' },
  site: { url: 'https://kodbrew.github.io/openconsentry/', domain: 'kodbrew.github.io/openconsentry' },

  // [lead, accent, tail] (drafts, see the README)
  slogan: {
    tr: ['', 'Kanıtlanabilir', ' onay.'],
    en: ['Consent you can ', 'prove', '.'],
  },

  // ── Palette ─────────────────────────────────────────────────────────────────────────────────────────────
  // The panel's tokens (web/src/index.css). Seal passes 4.5:1 on Paper as text, so the accent-ink role is Seal itself.
  palette: {
    ink: { name: 'Ink', hex: '#18203A', token: '--ink', use: 'ana renk, metin, koyu zemin', role: 'Metin, O halkası ve logo yazısı; ikonların ve sosyal görsellerin koyu zemini.' },
    paper: { name: 'Paper', hex: '#F5F6F8', token: '--paper', use: 'açık zemin', role: 'Panelin açık sayfa zemini.' },
    accent: { name: 'Seal', hex: '#0E7A6D', token: '--seal', use: 'C halkası, “yürürlükte” durumu', role: 'Simgedeki açık C; panelde “yürürlükte” ve “kabul edildi”. Açık zeminde metin olarak da geçer (4,83:1).' },
    muted: { name: 'Slate', hex: '#6B7389', token: '--muted', use: 'ikincil metin, çizgi', role: 'İkincil metin, açıklama, pasif durum. Küçük metinde Paper üzerinde sınırda (4,38:1): beyaz zeminde kullanın.' },
    accentInk: { name: 'Seal (metin)', hex: '#0E7A6D', token: '--seal', use: 'açık zeminde vurgu tonlu metin', role: 'Seal’in kendisi: Paper üzerinde 4,83:1, beyazda 5,22:1. Ayrı bir koyu ton gerekmez.' },
    white: { name: 'White', hex: '#FFFFFF', token: '--sheet', use: 'belge yüzeyi, tek renk beyaz', role: 'Belgelerin basıldığı yüzey; tek renk beyaz sürüm.' },
    mist: { name: 'Mist', hex: '#E8EBF3', token: '--ink (koyu tema)', use: 'koyu zeminde O ve yazı', role: 'Koyu zeminde Ink’in yerini alır: O halkası, logo yazısı, metin.' },
    sealLight: { name: 'Seal Light', hex: '#3FB9A7', token: '--seal (koyu tema)', use: 'koyu zeminde C halkası', role: 'Koyu zeminde Seal’in yerini alır: simgedeki C, vurgulanan kelime.' },
    night: { name: 'Night', hex: '#0E1222', token: '--paper (koyu tema)', use: 'panelin koyu tema zemini', role: 'Panelin koyu tema sayfa zemini.' },
  },
  // Dark grounds (color-on-dark, color-on-ink, icons, social images) use these tones instead of paper / accent.
  onDark: { body: 'mist', accent: 'sealLight' },
  usage: [['paper', 45], ['ink', 35], ['muted', 10], ['white', 5], ['accent', 5]],
  contrastPairs: [['ink', 'paper'], ['accentInk', 'paper'], ['muted', 'paper'], ['muted', 'white'], ['mist', 'ink'], ['sealLight', 'ink'], ['mist', 'night'], ['accent', 'ink']],

  // ── Typefaces (Google Fonts, SIL OFL) ───────────────────────────────────────────────────────────────────
  fonts: {
    families: {
      sans: { name: 'IBM Plex Sans', use: 'Birincil · logo, başlık, metin', license: { file: 'OFL-IBMPlexSans.txt', url: 'https://raw.githubusercontent.com/google/fonts/main/ofl/ibmplexsans/OFL.txt', copyright: 'Copyright © 2017 IBM Corp. with Reserved Font Name "Plex"' } },
      mono: { name: 'IBM Plex Mono', use: 'İkincil · kod, etiket, teknik bilgi', license: { file: 'OFL-IBMPlexMono.txt', url: 'https://raw.githubusercontent.com/google/fonts/main/ofl/ibmplexmono/OFL.txt', copyright: 'Copyright © 2017 IBM Corp. with Reserved Font Name "Plex"' } },
    },
    roles: {
      regular: ['sans', 400, 'IBMPlexSans-Regular.ttf'],
      medium: ['sans', 500, 'IBMPlexSans-Medium.ttf'],
      semibold: ['sans', 600, 'IBMPlexSans-SemiBold.ttf'],
      monoMedium: ['mono', 500, 'IBMPlexMono-Medium.ttf'],
    },
    use: { wordmark: 'semibold', slogan: 'semibold', tagline: 'regular', domain: 'monoMedium', heading: 'semibold', text: 'regular', mono: 'monoMedium' },
    turkish: ['sans', 'mono'],
  },
  typeScale: [
    { name: 'Display', role: 'semibold', size: 64, line: 68, tracking: -0.03, sample: 'slogan' },
    { name: 'H1', role: 'semibold', size: 44, line: 50, tracking: -0.025, sample: 'Her onay, kaydıyla birlikte' },
    { name: 'H2', role: 'semibold', size: 32, line: 38, tracking: -0.02, sample: 'Belge sürümleri ve kanıt' },
    { name: 'H3', role: 'medium', size: 22, line: 28, tracking: -0.01, sample: 'Gizlilik politikası · v3' },
    { key: 'body', name: 'Gövde', role: 'regular', size: 16, line: 24, tracking: 0, sample: 'OpenConsentry, kendi sunucunuzda çalışan açık kaynaklı bir onay yöneticisi. Her kabulü, hangi metnin hangi sürümüne verildiğiyle birlikte saklar.' },
    { name: 'Küçük', role: 'regular', size: 14, line: 20, tracking: 0, sample: 'Yürürlük tarihi 1 Ocak 2027 · Çağrı izni · Şartlar' },
    { name: 'Etiket', role: 'monoMedium', size: 12, line: 16, tracking: 0.06, upper: true, sample: 'Yürürlükte · v3 · ğüşiöç' },
    { name: 'Kod', role: 'monoMedium', size: 14, line: 20, tracking: 0, sample: 'npm run build   # kiti yeniden üretir' },
  ],

  // ── Logo construction ───────────────────────────────────────────────────────────────────────────────────
  // "Open" in Regular, "Consentry" in SemiBold (the panel's own lockup). runs: [text, font role]; joined = name.
  wordmark: { tracking: -0.015, runs: [['Open', 'regular'], ['Consentry', 'semibold']] },
  // As in the former brand/logo.svg: the capitals' ink is 0.68 × the mark height; the gap is 0.32 × the mark width.
  logo: { capRatio: 0.68, gapRatio: 0.32 },

  // ── The mark (hooks) ────────────────────────────────────────────────────────────────────────────────────
  mark: {
    grid: 32,
    clear: LINKS.r, //                    X = one link's radius
    clearNote: 'bir halkanın yarıçapı',
    mono: 'body', //                      the C is a shape of its own: one-colour variants paint it in the body colour
    draw: () => links(LINKS, 1),
    legend: [
      `İki halka · yarıçap ${LINKS.r}, merkezler ${LINKS.d} birim arayla`,
      `Çizgi ${tr(LINKS.w)} · C ±${LINKS.open}° açık, uçları yuvarlak`,
      `Örgü boşluğu · kesişmenin iki yanında ±${tr(LINKS.gap)}°`,
    ],
  },
  // The small drawing (heavier stroke, wider opening and gaps) at half scale on the 16 grid. The weave gaps close up
  // at 24 px in the standard drawing, so everything under 32 px uses it.
  markSmall: {
    grid: 16,
    below: 32,
    mono: 'body',
    draw: () => links(LINKS_SMALL, 0.5),
    legend: `çizgi ${tr(LINKS_SMALL.w / 2)} px, C ±${LINKS_SMALL.open}° açık, boşluk ±${tr(LINKS_SMALL.gap)}°`,
  },

  minSizes: { markPx: 16, markMm: 6, logoPx: 96, logoMm: 28, wordmarkPx: 72, wordmarkMm: 22 },

  // ── Surfaces ────────────────────────────────────────────────────────────────────────────────────────────
  surfaces: { mobile: false },
  manifest: { name: 'OpenConsentry', short_name: 'OpenConsentry', display: 'standalone' },
  // Served straight from the repository's default branch (email clients need absolute https URLs, no SVG).
  email: { base: 'https://raw.githubusercontent.com/kodbrew/openconsentry/master/brand/email/' },
  // No social handle yet: the profile mock-up shows the domain instead.
  social: {},

  // The kit README is written in English (public, English-first repository); tests check its numbers in that format.
  readme: { lang: 'en' },

  // ── Build output ────────────────────────────────────────────────────────────────────────────────────────
  optimizePng: true,
  zip: { includePdf: true },
  budget: { pdfMB: 8, zipMB: 25 },

  // ── Guide copy (preview.html sections; Turkish, as in every house kit) ─────────────────────────────────────
  guide: {
    title: 'OpenConsentry marka kiti',
    lead: 'OpenConsentry marka kılavuzu: marka özü, renk, tipografi, logo ve kullanım kuralları, uygulama örnekleri ve tüm dosyalar.',
    elementNote: { mark: 'renkli sürümde açık C Seal, tek renkte iki halka aynı renk' },
    // Neutral tones of the guide page itself (the panel's --rule, a cool caption grey, --rule-strong / --wash).
    tones: { line: '#E2E5EC', caption: '#565E75', checker: ['#CFD4DE', '#EEF0F4'], text: '#3C4560', wash: '#E2E5EC', wash2: '#F8F9FB' },
    essence: {
      draft: true,
      who: 'OpenConsentry, kendi sunucunuzda çalışan açık kaynaklı bir onay yöneticisi. Kodbrew tarafından yayımlanır. Politikaları sürümler, her kabulü hangi metnin hangi sürümüne verildiğiyle birlikte kaydeder ve bu kaydı denetime açık tutar.',
      promiseNote: 'Her onayın arkasında bir kayıt vardır: kim, neye, ne zaman, hangi sürüme. Soran olduğunda gösterebilirsiniz.',
      values: [
        ['Kanıt', 'Söylediğimizi kayıtla gösteririz; tahmin ve süs yok.'],
        ['Açıklık', 'Kod açık, veri sizde, kayıt denetime açık.'],
        ['Sadelik', 'Hukuki işi sade bir araca çeviririz; gereksiz adım eklemeyiz.'],
      ],
      traits: [
        ['Sade', 'Kısa cümleler, tek fikir. Önce sonucu söyleriz.'],
        ['Sakin', 'Korkutmayız, abartmayız; ünlem kullanmayız.'],
        ['Güvenilir', 'Kesin olmayanı kesinmiş gibi söylemeyiz.'],
        ['Hukukça doğru, resmî değil', 'Terimi doğru kullanır, gerekince kısaca açıklarız.'],
      ],
      say: [
        'Gizlilik politikası v3 yürürlükte. 1.204 kullanıcı yeni sürümü kabul etti.',
        'Bu kabulün kanıt kaydını PDF olarak indirebilirsiniz.',
      ],
      dont: [
        'KVKK cezalarından %100 korunun!!!',
        'Hata: consent_record_v2 insert failed (code 23505).',
      ],
    },
    apps: {
      role: 'Geliştirici',
      email: null, //                    no public e-mail address: the business card mock-up shows phone and site only
      eyebrow: 'Açık kaynak onay yöneticisi',
      hero: 'Politikalarınızı sürümleyin, her kabulü kanıtıyla saklayın. Kendi sunucunuzda.',
      menu: ['Belgeler', 'Kurulum', 'GitHub'],
      cta: ['Kuruluma başla', 'GitHub’da gör'],
      contact: 'Belgeler',
      product: 'OpenConsentry',
      bio: 'Kendi sunucunuzda açık kaynak onay yöneticisi.',
      mailBody: 'Gizlilik politikasının 3. sürümü yarın yürürlüğe giriyor. Kabul kayıtları panelde.',
    },
  },
};
