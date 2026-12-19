import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/controller.dart';

import 'fixtures.dart';

/// Answers checks and records from queues; records what was sent.
class Server {
  final checks = <Object>[];
  final records = <Object>[];
  final recorded = <Map<String, dynamic>>[];

  ConsentClient client() => ConsentClient(
    baseUrl: 'https://consent.example.com',
    token: 'oc_ct_test',
    httpClient: MockClient((req) async {
      final Object next;
      if (req.url.path.endsWith('/check')) {
        next = checks.removeAt(0);
      } else {
        recorded.add(jsonDecode(req.body) as Map<String, dynamic>);
        next = records.removeAt(0);
      }
      if (next is Future<http.Response>) return next;
      if (next is http.Response) return next;
      return http.Response(js(next), 200);
    }),
  );
}

/// Opens [d] in the reader, reaches the end and accepts.
void readAndAccept(ConsentGateController c, ConsentDocument d) {
  c
    ..open(d)
    ..didOpen(d)
    ..reachedEnd(d)
    ..acceptInReader(d);
}

/// The form's document with this key.
ConsentDocument byKey(ConsentGateController c, String key) =>
    c.documents.firstWhere((d) => d.document == key);

void main() {
  late Server server;
  final terms = doc('terms');
  final news = doc('news', required: false);
  setUp(() => server = Server());

  ConsentGateController make({
    bool offerOptional = false,
    bool? requireScrollToEnd,
    List<Object>? errors,
    List<(GateResult, Receipt?)>? allows,
  }) => ConsentGateController(
    client: server.client(),
    gate: 'signup',
    offerOptional: offerOptional,
    requireScrollToEnd: requireScrollToEnd,
    metadata: {'screen': 'signup'},
    onAllow: (r, rc) => allows?.add((r, rc)),
    onError: (e) => errors?.add(e),
  );

  test('allow goes straight to allowed', () async {
    final allows = <(GateResult, Receipt?)>[];
    server.checks.add(gate('allow'));
    final c = make(allows: allows);
    expect(c.state, isA<GateLoading>());
    await c.check();
    expect(c.state, isA<GateAllowed>());
    expect(allows.single.$2, isNull);
  });

  test('offerOptional shows optional documents even when allowed', () async {
    server.checks.add(gate('allow', optional: [news]));
    final c = make(offerOptional: true);
    await c.check();
    expect(c.state, isA<GateConsent>());
    expect(c.ready, isTrue, reason: 'nothing required');
  });

  test('without offerOptional an allowed gate passes', () async {
    server.checks.add(gate('allow', optional: [news]));
    final c = make();
    await c.check();
    expect(c.state, isA<GateAllowed>());
  });

  test('an error keeps the gate closed and reports it', () async {
    final errors = <Object>[];
    server.checks.add(http.Response('', 400));
    final c = make(errors: errors);
    await c.check();
    expect(c.state, isA<GateFailed>());
    expect(errors.single, isA<ConsentError>());
  });

  test(
    'metadata JSON cannot hold is reported and the form leaves busy',
    () async {
      final errors = <Object>[];
      server.checks.add(gate('consent_required', pending: [terms]));
      final c = make(errors: errors);
      c.metadata = {'at': DateTime.now()};
      await c.check();
      readAndAccept(c, c.documents.single);
      await c.submit();
      expect(server.recorded, isEmpty, reason: 'nothing was sent');
      expect(
        errors.single,
        isA<ConsentError>().having((e) => e.code, 'code', 'bad_request'),
      );
      expect(c.busy, isFalse);
      expect(c.state, isA<GateConsent>());
      expect(c.saveError, isTrue);
    },
  );

  test('an unknown decision is an error', () async {
    server.checks.add(gate('maybe'));
    final c = make();
    await c.check();
    expect(c.state, isA<GateFailed>());
  });

  test('a box unlocks only after reading; accept in reader ticks', () async {
    server.checks.add(gate('consent_required', pending: [terms]));
    final c = make();
    await c.check();
    final d = c.documents.single;
    c.toggle(d);
    expect(c.agreed, isEmpty);
    expect(c.ready, isFalse);

    c.open(d);
    expect(c.openDocument, d);
    c.didOpen(d);
    c.close();
    expect(c.openDocument, isNull);
    c.toggle(d);
    expect(c.agreed, {d.versionId});
    c.toggle(d);
    expect(c.agreed, isEmpty);

    c.open(d);
    c.acceptInReader(d);
    expect(c.openDocument, isNull);
    expect(c.agreed, {d.versionId});
    expect(c.ready, isTrue);
  });

  test(
    'submit records required accepted and unticked optional declined',
    () async {
      final allows = <(GateResult, Receipt?)>[];
      server.checks.add(
        gate('consent_required', pending: [terms], optional: [news]),
      );
      server.records.add(receipt(gate: gate('allow')));
      final c = make(allows: allows);
      await c.check();
      expect(c.documents.map((d) => d.document), ['terms', 'news']);
      await c.submit();
      expect(server.recorded, isEmpty, reason: 'not ready');

      readAndAccept(c, c.documents.first);
      await c.submit();
      final body = server.recorded.single;
      expect(body['gate'], 'signup');
      expect(body['language'], 'en');
      expect(body['metadata'], {'screen': 'signup'});
      expect(body['decisions'], [
        {
          'document': 'terms',
          'version_id': 'terms-v1',
          'sha256': 'sha-terms-v1',
          'action': 'accept',
        },
        {
          'document': 'news',
          'version_id': 'news-v1',
          'sha256': 'sha-news-v1',
          'action': 'decline',
        },
      ]);
      expect(c.state, isA<GateAllowed>());
      expect(allows.single.$2, isNotNull);
      expect(c.busy, isFalse);
    },
  );

  test('a newer version in the receipt is shown', () async {
    server.checks.add(gate('consent_required', pending: [terms]));
    final v2 = doc('terms', version: 'v2');
    server.records.add(receipt(gate: gate('consent_required', pending: [v2])));
    final c = make();
    await c.check();
    readAndAccept(c, c.documents.single);
    await c.submit();
    expect(c.state, isA<GateConsent>());
    expect(c.documents.single.versionId, 'terms-v2');
    expect(c.ready, isFalse);
  });

  test('a receipt without a gate checks again', () async {
    server.checks
      ..add(gate('consent_required', pending: [terms]))
      ..add(gate('allow'));
    server.records.add(receipt());
    final c = make();
    await c.check();
    readAndAccept(c, c.documents.single);
    await c.submit();
    expect(c.state, isA<GateAllowed>());
  });

  test('a failed record reports the error and checks again', () async {
    final errors = <Object>[];
    server.checks
      ..add(gate('consent_required', pending: [terms]))
      ..add(gate('consent_required', pending: [terms]));
    server.records.add(http.Response('', 409));
    final c = make(errors: errors);
    await c.check();
    readAndAccept(c, c.documents.single);
    await c.submit();
    expect(errors.single, isA<ConsentError>());
    expect(c.state, isA<GateConsent>());
    expect(c.agreed, isEmpty, reason: 'the check reset the form');
    expect(c.saveError, isTrue, reason: 'the form says the answers were lost');
  });

  test('a transport error keeps the form; the retry reuses the key', () async {
    server.checks.add(gate('consent_required', pending: [terms]));
    server.records
      ..add(http.Response('', 503))
      ..add(http.Response('', 503))
      ..add(receipt(gate: gate('allow')));
    final c = make();
    await c.check();
    readAndAccept(c, c.documents.single);
    await c.submit();
    expect(c.state, isA<GateConsent>());
    expect(c.saveError, isTrue);
    expect(c.agreed, {c.documents.single.versionId}, reason: 'form kept');
    // The client retries a 503 once itself: two requests, one key.
    expect(server.recorded, hasLength(2));
    await c.submit();
    expect(c.state, isA<GateAllowed>());
    expect(c.saveError, isFalse);
    final keys = server.recorded.map((b) => b['idempotency_key']).toSet();
    expect(keys, hasLength(1), reason: 'the retry never records twice');
  });

  group('one idempotency key per request', () {
    /// Fails the first save (twice: the client retries a 503 once itself).
    Future<ConsentGateController> failedSave() async {
      server.checks.add(
        gate('consent_required', pending: [terms], optional: [news]),
      );
      server.records
        ..add(http.Response('', 503))
        ..add(http.Response('', 503))
        ..add(receipt(gate: gate('allow')));
      final c = make();
      await c.check();
      readAndAccept(c, byKey(c, 'terms'));
      await c.submit();
      expect(c.saveError, isTrue);
      return c;
    }

    List<Object?> keys() => [
      for (final b in server.recorded) b['idempotency_key'],
    ];

    test('the same request is sent again with the same key', () async {
      final c = await failedSave();
      await c.submit();
      expect(c.state, isA<GateAllowed>());
      expect(keys().toSet(), hasLength(1));
    });

    test(
      'a changed request after a lost save opens when the save landed',
      () async {
        final allows = <(GateResult, Receipt?)>[];
        server.checks.add(
          gate('consent_required', pending: [terms], optional: [news]),
        );
        server.records
          ..add(http.Response('', 503))
          ..add(http.Response('', 503));
        final c = make(allows: allows);
        await c.check();
        readAndAccept(c, byKey(c, 'terms'));
        await c.submit();
        final optional = byKey(c, 'news');
        c
          ..open(optional)
          ..didOpen(optional)
          ..close();
        server.checks.add(gate('allow'));
        await c.submit();
        expect(c.state, isA<GateAllowed>());
        expect(server.recorded, hasLength(2), reason: 'nothing recorded twice');
        expect(allows.single.$2, isNull);
      },
    );

    test(
      'changed decisions after a lost save are recorded with a new key',
      () async {
        server.checks.add(
          gate('consent_required', pending: [terms], optional: [news]),
        );
        server.records
          ..add(
            http.Response('', 503),
          ) // both attempts land, their answers are lost
          ..add(http.Response('', 503))
          ..add(receipt(gate: gate('allow')));
        final c = make();
        await c.check();
        readAndAccept(c, byKey(c, 'terms'));
        readAndAccept(c, byKey(c, 'news'));
        await c.submit();
        c.toggle(byKey(c, 'news')); // marketing unticked: a new choice
        await c.submit();
        expect(c.state, isA<GateAllowed>());
        expect(server.recorded, hasLength(3));
        expect(keys()[2], isNot(keys()[0]));
        final news2 = (server.recorded[2]['decisions'] as List<dynamic>)
            .cast<Map<String, dynamic>>()
            .firstWhere((d) => d['document'] == 'news');
        expect(news2['action'], 'decline');
      },
    );

    test(
      'a landed save is never recorded again, even when the gate now asks for more',
      () async {
        final allows = <(GateResult, Receipt?)>[];
        final privacy = doc('privacy');
        server.checks.add(
          gate('consent_required', pending: [terms], optional: [news]),
        );
        server.records
          ..add(http.Response('', 502))
          ..add(http.Response('', 502));
        final c = make(allows: allows);
        await c.check();
        readAndAccept(c, byKey(c, 'terms'));
        await c.submit();
        final optional = byKey(c, 'news');
        c
          ..open(optional)
          ..didOpen(optional)
          ..close();
        // The save landed; meanwhile a new required document was published.
        server.checks.add(gate('consent_required', pending: [privacy]));
        await c.submit();
        expect(server.recorded, hasLength(2), reason: 'no second recording');
        expect(c.state, isA<GateConsent>());
        expect(c.documents.map((d) => d.document), ['privacy']);
        expect(allows, isEmpty);
      },
    );

    test('opening another document takes a new key', () async {
      final c = await failedSave();
      server.checks.add(
        gate('consent_required', pending: [terms], optional: [news]),
      );
      final optional = byKey(c, 'news');
      c
        ..open(optional)
        ..didOpen(optional)
        ..close();
      await c.submit();
      expect(c.state, isA<GateAllowed>());
      expect(keys()[2], isNot(keys()[0]), reason: 'the presentation changed');
    });

    test('new metadata takes a new key', () async {
      final c = await failedSave();
      server.checks.add(
        gate('consent_required', pending: [terms], optional: [news]),
      );
      c.metadata = {'screen': 'checkout'};
      await c.submit();
      expect(keys()[2], isNot(keys()[0]));
    });

    test('a new check starts with a new key', () async {
      final c = await failedSave();
      c.gate = 'checkout';
      server.checks.add(
        gate('consent_required', pending: [terms], optional: [news]),
      );
      await c.check();
      readAndAccept(c, byKey(c, 'terms'));
      await c.submit();
      expect(keys()[2], isNot(keys()[0]));
      expect(server.recorded[2]['gate'], 'checkout');
    });
  });

  group('the scroll rule', () {
    test('the gate setting decides when the screen does not', () async {
      server.checks
        ..add({
          ...gate('consent_required', pending: [terms]),
          'require_scroll_to_end': true,
        })
        ..add(gate('consent_required', pending: [terms]));
      final c = make();
      await c.check();
      final d = c.documents.single;
      expect(c.scrollRequired, isTrue);
      c.didOpen(d);
      expect(c.isUnlocked(d), isFalse, reason: 'opened is not enough');
      c.acceptInReader(d);
      expect(c.agreed, isEmpty, reason: 'accept is ignored while locked');
      c.reachedEnd(d);
      expect(c.isUnlocked(d), isTrue);

      await c.check();
      expect(c.scrollRequired, isFalse, reason: 'missing is false');
      c.didOpen(c.documents.single);
      expect(c.isUnlocked(c.documents.single), isTrue);
    });

    test(
      'every reader open starts with no progress and Accept locked',
      () async {
        server.checks.add({
          ...gate('consent_required', pending: [terms, doc('privacy')]),
          'require_scroll_to_end': true,
        });
        final c = make();
        await c.check();
        final t = c.documents.first;
        final p = c.documents.last;
        void expectFreshOpen(ConsentDocument d, String what) {
          c
            ..open(d)
            ..didOpen(d);
          expect(c.readerProgress, 0, reason: '$what: progress starts at 0');
          expect(c.readerAtEnd, isFalse, reason: what);
          expect(
            c.canAcceptInReader,
            isFalse,
            reason: '$what: Accept is locked',
          );
          c.acceptInReader(d);
          expect(c.agreed, isEmpty, reason: '$what: Accept is ignored');
          expect(c.openDocument, d, reason: '$what: the reader stays open');
        }

        expectFreshOpen(t, 'first open');
        c
          ..readerProgressed(t, 0.4)
          ..close();
        expectFreshOpen(t, 'same document, after a partial read');
        c.reachedEnd(t);
        expect(c.readerProgress, 1);
        expect(c.canAcceptInReader, isTrue);
        c.close();
        expect(c.isUnlocked(t), isTrue, reason: 'the box stays unlocked');
        expectFreshOpen(t, 'same document, after reaching the end');
        c.close();
        expectFreshOpen(p, 'another document');
      },
    );

    test(
      'the end reached earlier in the same session stays evidence',
      () async {
        server.checks.add({
          ...gate('consent_required', pending: [terms]),
          'require_scroll_to_end': true,
        });
        server.records.add(receipt(gate: gate('allow')));
        final c = make();
        await c.check();
        final d = c.documents.single;
        c
          ..open(d)
          ..didOpen(d)
          ..reachedEnd(d)
          ..close()
          ..open(d)
          ..didOpen(d)
          ..readerProgressed(d, 0.2)
          ..close(); // closed early
        expect(c.isUnlocked(d), isTrue, reason: 'the box stays unlocked');
        c.toggle(d);
        expect(c.agreed, {d.versionId});
        await c.submit();
        expect(server.recorded.single['presentation']['scrolled_documents'], [
          'terms',
        ]);
      },
    );

    test('a new gate session starts with no scroll evidence', () async {
      for (var i = 0; i < 3; i++) {
        server.checks.add({
          ...gate('consent_required', pending: [terms]),
          'require_scroll_to_end': true,
        });
      }
      final a = make();
      await a.check();
      final d = a.documents.single;
      a
        ..open(d)
        ..didOpen(d)
        ..reachedEnd(d)
        ..close();
      expect(a.isUnlocked(d), isTrue);
      // The same gate checked again starts over.
      await a.check();
      expect(a.isUnlocked(d), isFalse, reason: 'checked again: no evidence');
      a.dispose();

      final b = make();
      await b.check();
      final again = b.documents.single;
      expect(again.versionId, d.versionId);
      expect(b.isUnlocked(again), isFalse, reason: 'locked in a new gate');
      b.toggle(again);
      expect(b.agreed, isEmpty);
      expect(b.presentation.scrolledDocuments, isEmpty);
      expect(b.presentation.openedDocuments, isEmpty);
    });

    test('the screen overrides the gate either way', () async {
      server.checks.add({
        ...gate('consent_required', pending: [terms]),
        'require_scroll_to_end': true,
      });
      final off = make(requireScrollToEnd: false);
      await off.check();
      expect(off.scrollRequired, isFalse);
      off.didOpen(off.documents.single);
      expect(off.isUnlocked(off.documents.single), isTrue);

      server.checks.add(gate('consent_required', pending: [terms]));
      final on = make(requireScrollToEnd: true);
      await on.check();
      expect(on.scrollRequired, isTrue);
      on.didOpen(on.documents.single);
      expect(on.isUnlocked(on.documents.single), isFalse);
    });
  });

  test('the explicit presentation is sent with the decisions', () async {
    server.checks.add({
      ...gate('consent_required', pending: [terms], optional: [news]),
      'require_scroll_to_end': false,
    });
    server.records.add(receipt(gate: gate('allow')));
    final c = make();
    await c.check();
    final t = c.documents.first;
    final n = c.documents.last;
    c
      ..open(t)
      ..didOpen(t)
      ..acceptInReader(t)
      ..open(n)
      ..didOpen(n)
      ..reachedEnd(n)
      ..close();
    await c.submit();
    expect(server.recorded.single['presentation'], {
      'method': 'explicit',
      'opened_documents': ['terms', 'news'],
      'scrolled_documents': ['news'],
      'scroll_required': false,
    });
  });

  test('nothing opened still sends every field, empty lists included', () {
    final p = const Presentation(
      method: PresentationMethod.explicit,
      scrolledDocuments: [],
      scrollRequired: true,
    ).toJson();
    expect(p, {
      'method': 'explicit',
      'opened_documents': <String>[],
      'scrolled_documents': <String>[],
      'scroll_required': true,
    });
  });

  test('progress counts the ticked required documents', () async {
    server.checks.add(
      gate(
        'consent_required',
        pending: [terms, doc('privacy')],
        optional: [news],
      ),
    );
    final c = make();
    await c.check();
    expect(c.requiredProgress, (accepted: 0, required: 2));
    readAndAccept(c, c.documents.first);
    readAndAccept(c, c.documents.last);
    expect(c.requiredProgress, (accepted: 1, required: 2));
  });

  test('the server theme is kept from the check', () async {
    server.checks.add({
      ...gate('consent_required', pending: [terms]),
      'theme': {
        'light': {'accent': '#2563EB'},
        'corner_radius': 12,
      },
    });
    final c = make();
    await c.check();
    expect(c.serverTheme?.light.accent, '#2563EB');
    expect(c.serverTheme?.cornerRadius, 12);
  });

  test('the empty form continues to allowed', () async {
    final allows = <(GateResult, Receipt?)>[];
    server.checks.add(gate('allow', optional: []));
    final c = ConsentGateController(
      client: server.client(),
      gate: 'signup',
      onAllow: (r, rc) => allows.add((r, rc)),
    );
    await c.check();
    expect(c.state, isA<GateAllowed>());
    server.checks.add(gate('consent_required'));
    await c.check();
    expect(c.documents, isEmpty);
    server.checks.add(gate('allow'));
    await c.finishEmpty();
    expect(c.state, isA<GateAllowed>());
  });

  group('a late submit answer', () {
    late Completer<http.Response> answer;
    late List<(GateResult, Receipt?)> allows;
    late ConsentGateController c;

    Future<void> startSubmit() async {
      allows = [];
      answer = Completer<http.Response>();
      server.checks.add(gate('consent_required', pending: [terms]));
      server.records.add(answer.future);
      c = make(allows: allows);
      await c.check();
      readAndAccept(c, c.documents.single);
    }

    Future<void> flush() async {
      for (var i = 0; i < 10; i++) {
        await Future<void>.delayed(Duration.zero);
      }
    }

    http.Response allowReceipt() =>
        http.Response(js(receipt(gate: gate('allow'))), 201);

    test('does not open a gate that changed meanwhile', () async {
      await startSubmit();
      final submitting = c.submit();
      await flush();
      expect(server.recorded, hasLength(1), reason: 'record is in flight');

      // The widget switches to another gate and client.
      final other = Server()
        ..checks.add(gate('consent_required', pending: [terms]));
      c
        ..client = other.client()
        ..gate = 'checkout';
      await c.check();
      expect(c.state, isA<GateConsent>());

      answer.complete(allowReceipt());
      await submitting;
      expect(c.state, isA<GateConsent>());
      expect(allows, isEmpty);
    });

    test('does not open the gate for another client', () async {
      await startSubmit();
      final submitting = c.submit();
      await flush();
      c.client = Server().client(); // another customer, no check yet
      answer.complete(allowReceipt());
      await submitting;
      expect(c.state, isNot(isA<GateAllowed>()));
      expect(allows, isEmpty);
    });

    test('a receipt for another customer is not trusted', () async {
      await startSubmit();
      server.checks.add(gate('consent_required', pending: [terms]));
      final submitting = c.submit();
      answer.complete(
        http.Response(
          js(receipt(gate: {...gate('allow'), 'customer': 'user-7'})),
          201,
        ),
      );
      await submitting;
      expect(c.state, isA<GateConsent>());
      expect(allows, isEmpty);
    });
  });
}
