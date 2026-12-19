import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';

import 'fixtures.dart';

/// A document as `GET /v1/client/documents/{key}` returns it.
Map<String, dynamic> document({String? publicUrl}) => {
  ...doc('terms', category: 'contract'),
  'title': 'Terms of use',
  'body_html': '<p>Hi</p>',
  'public_url': publicUrl,
  'versions': [
    {
      'version': 3,
      'effective_at': '2026-12-01T10:00:00Z',
      'languages': ['en', 'tr'],
    },
    {
      'version': 2,
      'effective_at': '2026-06-01T10:00:00Z',
      'languages': ['en'],
    },
  ],
};

Map<String, dynamic> paywall(
  List<Map<String, dynamic>> pending, {
  List<Map<String, dynamic>> optional = const [],
}) => {
  ...gate('consent_required', pending: pending, optional: optional),
  'gate': 'paywall',
  'language': 'tr',
};

void main() {
  final requests = <http.Request>[];
  setUp(requests.clear);

  ConsentClient client(Object Function(http.Request req) answer) =>
      ConsentClient(
        baseUrl: 'https://consent.example.com',
        token: 'oc_ct_1',
        httpClient: MockClient((req) async {
          requests.add(req);
          return http.Response(js(answer(req)), 200);
        }),
      );

  Map<String, dynamic> body(int i) =>
      jsonDecode(requests[i].body) as Map<String, dynamic>;

  test('getDocument reads the client route with version and language', () async {
    final c = client(
      (_) => document(publicUrl: 'https://c.example.com/doc/d_abc'),
    );
    final d = await c.getDocument('terms');
    expect(d.category, DocumentCategory.contract);
    expect(d.publicUrl, 'https://c.example.com/doc/d_abc');
    expect(d.bodyHtml, '<p>Hi</p>');
    expect(d.versions!.map((v) => v.version), [3, 2]);
    expect(d.versions![0].languages, ['en', 'tr']);
    expect(d.versions![1].effectiveAt, '2026-06-01T10:00:00Z');

    await c.getDocument('terms & co', version: 2, language: 'tr');
    await c.getDocument('terms', language: 'en');
    await c.getDocument('terms', language: '');
    expect(requests.map((r) => '${r.method} ${r.url}'), [
      'GET https://consent.example.com/v1/client/documents/terms',
      'GET https://consent.example.com/v1/client/documents/terms%20%26%20co?version=2&language=tr',
      'GET https://consent.example.com/v1/client/documents/terms?language=en',
      'GET https://consent.example.com/v1/client/documents/terms',
    ]);
    expect(requests[0].headers['Authorization'], 'Bearer oc_ct_1');
    expect(requests[0].body, isEmpty);
  });

  test('documentUrl is the public url or null', () async {
    final c = client(
      (req) => req.url.path.endsWith('/terms')
          ? document(publicUrl: 'https://c.example.com/doc/d_abc')
          : document(),
    );
    expect(await c.documentUrl('terms'), 'https://c.example.com/doc/d_abc');
    expect(await c.documentUrl('privacy'), isNull);
  });

  test('a document without a category counts as consent', () {
    final d = ConsentDocument.fromJson(doc('old'));
    expect(d.category, DocumentCategory.consent);
    expect(d.publicUrl, isNull);
    expect(d.versions, isNull);
  });

  test('clickwrap and explicit documents split the required pending ones', () {
    final res = GateResult.fromJson(
      paywall(
        [
          doc('terms', category: 'contract'),
          doc('kvkk', category: 'consent'),
          doc('privacy', category: 'notice'),
          doc('legacy'),
        ],
        optional: [doc('news', category: 'contract', required: false)],
      ),
    );
    expect(clickwrapDocuments(res).map((d) => d.document), [
      'terms',
      'privacy',
    ]);
    expect(explicitDocuments(res).map((d) => d.document), ['kvkk', 'legacy']);
    expect(clickwrapDocuments(null), isEmpty);
    expect(explicitDocuments(null), isEmpty);
  });

  test(
    'recordClickwrap accepts the pending contracts and notices with the presentation',
    () async {
      final c = client((_) => receipt());
      final res = GateResult.fromJson(
        paywall(
          [
            doc('terms', category: 'contract'),
            doc('privacy', category: 'notice'),
          ],
          optional: [doc('news', category: 'consent', required: false)],
        ),
      );
      c
        ..markDocumentOpened('terms')
        ..markDocumentOpened('elsewhere');
      await c.recordClickwrap(res, actionLabel: 'Satın al', surface: 'paywall');

      final r = requests.single;
      expect('${r.method} ${r.url.path}', 'POST /v1/client/consents');
      final b = body(0);
      expect(b['gate'], 'paywall');
      expect(b['language'], 'tr');
      expect(b['decisions'], [
        {
          'document': 'terms',
          'version_id': 'terms-v1',
          'sha256': 'sha-terms-v1',
          'action': 'accept',
        },
        {
          'document': 'privacy',
          'version_id': 'privacy-v1',
          'sha256': 'sha-privacy-v1',
          'action': 'accept',
        },
      ]);
      expect(b['presentation'], {
        'method': 'clickwrap',
        'action_label': 'Satın al',
        'surface': 'paywall',
        'opened_documents': ['terms'],
      });
    },
  );

  test('a given language wins over the gate check\'s', () async {
    final c = client((_) => receipt());
    final res = GateResult.fromJson(
      paywall([doc('terms', category: 'contract')]),
    );
    await c.recordClickwrap(
      res,
      actionLabel: 'Buy',
      surface: 'paywall',
      language: 'en',
      idempotencyKey: 'k1',
      metadata: {'plan': 'pro'},
    );
    final b = body(0);
    expect(b['language'], 'en');
    expect(b['idempotency_key'], 'k1');
    expect(b['metadata'], {'plan': 'pro'});
  });

  test('opened_documents is always sent, empty too', () async {
    final c = client((_) => receipt());
    final res = GateResult.fromJson(
      paywall([
        doc('terms', category: 'contract'),
        doc('privacy', category: 'notice'),
      ]),
    );
    await c.recordClickwrap(res, actionLabel: 'Buy', surface: 'paywall');
    expect(body(0)['presentation'], {
      'method': 'clickwrap',
      'action_label': 'Buy',
      'surface': 'paywall',
      'opened_documents': <Object>[],
    });
  });

  test(
    'recordClickwrap refuses a gate with pending consent documents and sends nothing',
    () async {
      final c = client((_) => receipt());
      final res = GateResult.fromJson(
        paywall([
          doc('terms', category: 'contract'),
          doc('kvkk', category: 'consent'),
          doc('legacy', category: ''),
        ]),
      );
      await expectLater(
        c.recordClickwrap(res, actionLabel: 'Buy', surface: 'paywall'),
        throwsA(
          isA<ConsentRequiresExplicitError>()
              .having((e) => e.documents, 'documents', ['kvkk', 'legacy'])
              .having((e) => e.status, 'status', 422)
              .having((e) => e.code, 'code', 'consent_requires_explicit'),
        ),
      );
      expect(requests, isEmpty);
    },
  );

  test(
    'the server\'s 422 consent_requires_explicit is the same error',
    () async {
      final c = ConsentClient(
        baseUrl: 'https://consent.example.com',
        token: 'oc_ct_1',
        httpClient: MockClient(
          (_) async => http.Response(
            js({
              'error': {
                'code': 'consent_requires_explicit',
                'message': 'kvkk cannot be accepted with clickwrap',
                'details': {
                  'documents': ['kvkk'],
                },
              },
            }),
            422,
          ),
        ),
      );
      final res = GateResult.fromJson(
        paywall([doc('terms', category: 'contract')]),
      );
      await expectLater(
        c.recordClickwrap(res, actionLabel: 'Buy', surface: 'paywall'),
        throwsA(
          isA<ConsentRequiresExplicitError>()
              .having((e) => e.documents, 'documents', ['kvkk'])
              .having((e) => e.status, 'status', 422)
              .having(
                (e) => e.message,
                'message',
                'kvkk cannot be accepted with clickwrap',
              ),
        ),
      );
    },
  );

  test('with nothing to accept recordClickwrap sends nothing', () async {
    final c = client((_) => receipt());
    final r = await c.recordClickwrap(
      GateResult.fromJson(gate('allow')),
      actionLabel: 'Buy',
      surface: 'paywall',
    );
    expect(r.events, isEmpty);
    expect(r.gate, isNull);
    expect(requests, isEmpty);
  });

  test(
    'plain record sends no presentation, and each client has its own opened set',
    () async {
      final a = client((_) => receipt());
      final b = client((_) => receipt());
      await a.record(
        decisions: const [
          DecisionInput(
            document: 'terms',
            versionId: 'v2',
            sha256: 'abc',
            action: DecisionAction.accept,
          ),
        ],
      );
      expect(body(0).containsKey('presentation'), isFalse);
      a.markDocumentOpened('terms');
      expect(a.openedDocuments, {'terms'});
      expect(b.openedDocuments, isEmpty);
      expect(() => a.openedDocuments.add('x'), throwsUnsupportedError);
      a.resetOpenedDocuments();
      expect(a.openedDocuments, isEmpty);
    },
  );

  test('record sends a presentation as given', () async {
    final c = client((_) => receipt());
    await c.record(
      decisions: const [],
      presentation: const Presentation(method: PresentationMethod.explicit),
    );
    expect(body(0)['presentation'], {
      'method': 'explicit',
      'opened_documents': <Object>[],
    });
  });

  test('opened documents keep the order first opened', () {
    final c = client((_) => receipt())
      ..markDocumentOpened('b')
      ..markDocumentOpened('a')
      ..markDocumentOpened('b');
    expect(c.openedDocuments.toList(), ['b', 'a']);
  });
}
