# Documents and versions

A **document** is a legal text that lives a long time: "Terms of use", "Privacy notice", "Marketing consent". It has a key that your code and gates refer to (`terms`), a display name, and a free-text kind label. The text itself lives in **versions**.

## The life of a version

```
 draft ──publish──▶ scheduled ──effective date passes──▶ in effect ──newer one takes effect──▶ superseded
   │
   └─discard (only when an earlier version is published)
```

- **Draft.** A document has at most one draft. Starting a draft copies the latest version's texts, so you edit rather than retype. Editors can save drafts as often as they like.
- **Publish.** A publisher freezes the draft. From then on its text, in every language, can never change; database triggers enforce this, not just the app. Publishing records who published it and when.
- **Effective date.** "Now" or a future time, never the past. A newer version must take effect after the previous one. Until its date, a published version is **scheduled**, and customers keep being asked about the version in effect.
- **In effect.** The newest published version whose date has passed. Gates ask customers to accept this one.
- **Superseded.** Older published versions stay forever. Evidence points at them, and you can still read and compare them.

There is no "edit a published version". A correction is a new version. That is the point: a customer accepted exactly that text, and the record must keep meaning that.

## Two people editing

Every draft has a revision number. Saving sends the revision you started from; if someone else saved in between, you get `stale_revision` and the panel asks you to reload instead of silently overwriting their work. Publishing checks the revision too, so you publish exactly the text you reviewed.

## Languages

A workspace has a default language and optional others. A version holds one title and text per language.

- **Publishing needs the default language.** The default-language text must be filled in. Other languages are optional, and any language present must not be empty.
- **Fallback.** A customer who asks for a language the version doesn't have gets the default-language text. The evidence records which language was actually shown.
- **Language variants.** `tr-TR` and `tr` are treated alike; only the first two letters count.

## What text is allowed

When a draft is saved, its HTML is cleaned to a fixed set of tags:
- **Text and structure:** paragraphs, line breaks, headings up to h4, bold, italic, underline, strikethrough, lists, quotes, code, sub- and superscript, highlight, tables.
- **Links:** `http`, `https`, `mailto` and `tel` only. They open in a new tab without a referrer.

Scripts, styles, images, iframes, event handlers and anything else are removed. That makes it safe for the SDKs to show the text as HTML, in a page or in a mobile WebView.

## The fingerprint

When a version is published, each language's text gets a SHA-256 fingerprint of its exact bytes. A gate check returns that fingerprint with the text. A decision must send it back, so the evidence states precisely which bytes the customer saw, and anyone can re-check it later from an export.

## Archiving

A document that is no longer used can be archived. It must first be removed from every gate, so a gate can't silently stop asking for it. Archived documents keep their versions and evidence, and can be restored.

## In the API

- `GET /v1/documents`: the documents in effect, without text (for a footer or a "legal" page).
- `GET /v1/documents/{key}?language=tr`: the version in effect, with text.
- `GET /v1/documents/{key}/versions/{n}`: any published version, for example to show a customer what they accepted back then.
