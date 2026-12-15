# How it works

OpenConsentry answers one question for your application: **may this person continue, or do they first have to accept something?** It also keeps proof of every answer.

## The parts

- **Workspace.** One per application. Its documents, customers, keys and evidence never mix with another workspace's.
- **Document.** A legal text such as terms of use, a privacy notice, a KVKK notice, or marketing consent. It has versions; a published version never changes, so a correction is a new version with its own effective date.
- **Gate.** A named moment in your app, such as `signup`, `checkout` or `booking`. It lists the documents that matter there, each marked **required** or **optional**.
- **Customer.** A person in your app, identified by your own user id. OpenConsentry needs no email or name.
- **Evidence.** Every accept, decline and withdrawal is stored with the exact version and a fingerprint of the exact text shown, and linked into a tamper-evident chain.

## What happens at a gate

```
Your app                            OpenConsentry
────────                            ─────────────
"user-42 wants to sign up"
  checkGate('signup', user-42)  ──▶  For each document in the gate:
                                     which version is in effect now,
                                     and which did user-42 last accept?
                               ◀──  allow
                                     or consent_required + the documents
                                     to show (title, text, version, fingerprint)

If allow: continue.
Otherwise: show the documents.
  user ticks the boxes
  record(decisions)             ──▶  Checks each decision is for the version
                                     in effect and the text shown, stores
                                     the evidence, answers again
                               ◀──  allow
Continue.
```

**Your app never decides what to show.** The answer tells it. When you publish version 2 of your terms, every customer who accepted version 1 gets `consent_required` at their next check, with version 2's text, and continues once they accept it. Your app's code doesn't change.

**Required documents block, optional ones never do.** An optional document such as marketing consent is offered as an unticked box. Leaving it unticked records a decline, and the same version is not offered again.

**It fails closed.** If OpenConsentry can't be reached, times out, or answers anything but `allow`, the person does not pass. A legal check that silently passes on errors proves nothing, so run OpenConsentry like any other critical service. See [Deployment](../reference/deployment).

**Stale screens are caught.** A decision carries the version and the fingerprint of the text the person saw. If a newer version took effect while they were reading, the decision is refused and the new text is shown.

## Where the screen comes from

You can draw the screen yourself from the check's answer, or use the ready-made React component:

```tsx
<ConsentGate client={client} gate="signup">
  <SignupForm />
</ConsentGate>
```

`<ConsentGate>` shows each pending document. A document's box unlocks once its text has been scrolled to the end, Continue is enabled when every required box is ticked, and the children render only after the server answers `allow`.

## What you can see afterwards

For any customer, in the panel or through the API, you can see:
- which version of each document they accepted, declined or withdrew;
- whether that is the version in effect now;
- the full history of their decisions with each one's evidence.

You can also export a customer's evidence as one bundle, for a data request or a dispute, and erase their personal data. Erased decisions stay in the chain but can no longer be linked to the person.

## Why the chain

Each evidence record includes a fingerprint (SHA-256) of itself and of the record before it. Change or delete any past record and every fingerprint after it stops matching. **Verify evidence** on the panel's Evidence page recomputes the whole chain and names the first record that doesn't match. Use it:
- before handing evidence to an auditor or a court;
- after restoring a backup;
- as a routine check.

The database also refuses edits to evidence rows, and the server logs the chain's head every hour, so a rewrite would have to change the logs as well.
