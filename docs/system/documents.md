# Documents and versions

A **document** is a legal text that lives a long time: "Terms of use", "Privacy notice", "Marketing consent". It has a key that your code and gates refer to (`terms`), a display name, and a free-text kind label. The text itself lives in **versions**.

## Categories

Every document has a **category**, which decides how a customer may accept it:
- **Consent**: explicit consent, such as marketing messages or *açık rıza* under KVKK. The customer must decide about it on its own. It can never be accepted with a purchase or sign-up button.
- **Contract**: terms of use, a sales contract. It may be accepted with the button that completes the action ([clickwrap](../integrate/clickwrap.md)).
- **Notice**: a privacy notice (*aydınlatma metni*). It is acknowledged, not consented to, and may also be shown through clickwrap.

A new document is consent until someone chooses otherwise, and so is every document that existed before categories did. While any document's category has not been confirmed, the panel shows a reminder at the top of every page that links to those documents. Choosing a category, even keeping consent, confirms it.

Only publishers and admins can set the category, and every change is written to the audit log (`document.category_changed`). The kind label stays free text; it does not change what the server allows.

## The life of a version

<VersionLifecycle />

- **Draft.** A document has at most one draft. Starting a draft copies the latest version's texts, so you edit rather than retype. Editors can save drafts as often as they like.
- **Publish.** A publisher freezes the draft. From then on its text, in every language, can never change; database triggers enforce this, not just the app. Publishing records who published it and when.
- **Effective date.** "Now" or a future time, at most 10 years ahead. A newer version must take effect after the previous one. A past date is only for the texts an earlier system showed, so their [imported decisions](../guide/import.md#past-effective-dates) can keep their real dates, and only while no decision about the document has been recorded in OpenConsentry. The publication time (`published_at`) always comes from the server clock, and a version whose effective date is more than a minute before it is marked **backdated** in the panel, the API, exports and the audit log. Until its date, a published version is **scheduled**, and customers keep being asked about the version in effect.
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

## Machine translation

An editor can have a language of the draft translated by DeepL or ChatGPT (OpenAI). The panel offers it on an empty language ("Translate from Turkish with DeepL") and in the editor toolbar ("Translate from Turkish…") for a language that already has text, after asking before it replaces that text.

- **What is sent, and where.** The title and the cleaned text of the default language, as they are in the draft, go to the provider the editor picks, together with the two language codes. Nothing else: no customer, consent, evidence or workspace data, and no names or emails of panel users. The first translation in a browser session says where the text goes.
- **Nothing is published by the machine.** The translation comes back to the editor and goes into the draft's language like typed text, with the note "Machine translation. Read it carefully before publishing." The draft then saves as usual, and customers see it only once someone publishes the version.
- **The answer is cleaned too.** It goes through the same HTML cleaning as any saved text, so a provider cannot add scripts or other markup.
- **Who may use it.** The server needs at least one provider key ([configuration](../reference/configuration.md#machine-translation)), the workspace must allow it, and the person must be an editor or above. Only an instance admin allows it, per workspace, under **Instance administration**; workspace admins see the setting in **Settings** but cannot change it. Turning it on or off is written to the audit log.
- **Limits.** At most 200 KB of HTML per translation, 30 translations per workspace in 10 minutes, and two minutes per call.
- **Audit.** Every call that sent text is logged as `document.translated` with the provider, the two languages and whether it worked, never the text.

## What text is allowed

When a draft is saved, its HTML is cleaned to a fixed set of tags:
- **Text and structure:** paragraphs, line breaks, headings up to h4, bold, italic, underline, strikethrough, lists, quotes, code, sub- and superscript, highlight, tables.
- **Links:** `http`, `https`, `mailto` and `tel` only. They open in a new tab without a referrer.

Scripts, styles, images, iframes, event handlers and anything else are removed. That makes it safe for the SDKs to show the text as HTML, in a page or in a mobile WebView.

## The fingerprint

When a version is published, each language's text gets a SHA-256 fingerprint of its exact bytes. A gate check returns that fingerprint with the text. A decision must send it back, so the evidence states precisely which bytes the customer saw, and anyone can re-check it later from an export.

## Archiving

A document that is no longer used can be archived. It must first be removed from every gate, so a gate can't silently stop asking for it. Archived documents keep their versions and evidence, and can be restored.

## Public links

A document can have a public page that anyone can open without signing in: for a link in a footer, an app store listing, an e-mail or a printed receipt. It is off by default.

- **Turning it on.** On the document's page in the panel, switch on **Public link**. The panel shows the address with a copy button: `https://<your server>/doc/<workspace>/<document>`, for example `/doc/shop/terms`. The first part is the workspace's slug. The second is the document's own slug, made from its key the first time the link is turned on.
- **What the page shows.** The version in effect, with the workspace's name as the publisher, the version number and its effective date, a switch between the languages that version has, and the history of versions that have taken effect. Each history entry has its own address (`?v=2`), which keeps showing that version after newer ones take effect. Scheduled versions are never shown. The page has no scripts, works in dark mode and on a phone, and prints as a clean black-on-white copy with the address and version at the top.
- **Changing the address.** The document's slug can be edited under the link: 1 to 40 lowercase letters, digits and dashes, unique in the workspace. The old address stops working at once, with no redirect, so the panel asks before saving.
- **Turning it off.** The page disappears at once. The slug is kept, so turning the link on again brings back the same address. Turn it off when a page should no longer be read.
- **Not found looks the same.** A wrong address, a link that was turned off or whose slug changed, an archived document and a document with nothing in effect all show the same "not found" page. The page does not say which documents exist.
- **Not for search engines.** The pages tell search engines not to index them.

Only publishers and admins can turn a link on or off or change its slug, and each is written to the audit log (`document.public_link_enabled`, `document.public_link_disabled`, `document.public_slug_changed`). The workspace slug cannot be changed, and no workspace can be called `assets`: that path holds the pages' stylesheet and fonts. Every document the API returns has `public_url`, the address, or `null` while the link is off.

The address is built from [`OC_PUBLIC_URL`](../reference/configuration.md) only, so set it to the address your customers reach the server at. Without it the link can still be turned on and the page is served at `/doc/…` on any address the server answers, but the panel shows no link and `public_url` is `null` in API responses: the address an app or an operator happened to use, often an internal one, is never handed to customers. Caches may keep a page for up to five minutes, and a page pinned to a version (`?v=`) for up to a day, even after the link is turned off.

## In the API

- `GET /v1/documents`: the documents in effect, without text (for a footer or a "legal" page).
- `GET /v1/documents/{key}?language=tr`: the version in effect, with text.
- `GET /v1/documents/{key}/versions/{n}`: any published version, for example to show a customer what they accepted back then.
- `GET /v1/client/documents/{key}`: for a client token, the text and version history to show in the app's own reader.
