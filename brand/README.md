# OpenConsentry brand

The mark is a closed **O** and an open **C**, linked like two links of a chain.
The O is the record already kept; the C is the next decision, still open.
Together they stand for what OpenConsentry does: each acceptance is linked to
the one before it, and the chain stays open to inspection.

## Files

| File | Use |
| --- | --- |
| `logo.svg` | Mark and wordmark, for light backgrounds. The default. |
| `logo-dark.svg` | Mark and wordmark, for dark backgrounds. |
| `logo-mono.svg` | Mark and wordmark in one colour (`currentColor`). Black as an `<img>`; inline it in HTML to colour it with CSS `color`. |
| `mark.svg` | Mark only, for light backgrounds: avatars, app icons, tight spaces. |
| `mark-dark.svg` | Mark only, for dark backgrounds. |
| `mark-mono.svg` | Mark only, in one colour (`currentColor`). |
| `favicon.svg` | Small-size drawing of the mark (heavier strokes, wider gaps) for 16 to 32 px. It follows the browser's light or dark scheme. Same file as `web/public/favicon.svg`. |

All files are plain SVG. The wordmark is converted to outlines, so no font has to be installed.

## Colours

| Role | Light background | Dark background |
| --- | --- | --- |
| Ink (O and wordmark) | `#18203A` | `#E8EBF3` |
| Seal (C) | `#0E7A6D` | `#3FB9A7` |
| Background it was drawn for | `#F5F6F8` or white | `#0E1222` |

These are the panel's `--ink` and `--seal` tokens (`web/src/index.css`). In the panel,
`web/src/components/logo.tsx` draws the same mark with `currentColor` and `var(--seal)`,
so it follows the theme on its own.

## Usage

- Keep clear space around the logo of at least the height of the C's opening (about half the mark's height).
- Smallest sizes: the full logo at 16 px tall; the mark at 16 px with `favicon.svg`, at 24 px and up with `mark.svg`.
- Use the two-colour version wherever you can. Use the mono version for single-colour printing, embossing, or a busy background, in ink, white or black.
- Do not recolour the two parts with other colours, add effects or outlines, rotate the mark, change the spacing between mark and wordmark, or set "OpenConsentry" in another typeface next to the mark.
- Write the name as one word, with capital O and C: **OpenConsentry**.

## Construction

The mark is drawn on a 32 by 32 grid: two circles of radius 8, 11 units apart, stroke 3.8.
The C opens 45 degrees either side of horizontal and ends round. Where the strokes cross,
the O passes over the C at the top and the C over the O at the bottom; the gaps are real
gaps (1.4 units clear), not background-coloured outlines, so the mark sits on any background
and still reads in one colour. The small drawing (`favicon.svg`, and the panel's compact
header) uses radius 8.2, centres 11.6 apart, stroke 4.4, opening 48 degrees and 1.8 units clear.

The wordmark is IBM Plex Sans (SIL Open Font License 1.1), the panel's own typeface:
"Open" in Regular (400), "Consentry" in SemiBold (600), tracking -0.015 em.
In the lockup the mark is 1.5 times the cap height, centred on the capitals, with 0.42 em
between the mark and the wordmark.
