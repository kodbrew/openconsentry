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
    token: 't',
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

void main() {
  late Server server;
  final terms = doc('terms');
  final news = doc('news', required: false);
  setUp(() => server = Server());

  ConsentGateController make({
    bool offerOptional = false,
    List<Object>? errors,
    List<(GateResult, Receipt?)>? allows,
  }) => ConsentGateController(
    client: server.client(),
    gate: 'signup',
    offerOptional: offerOptional,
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
    c.markRead(d);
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

      c.acceptInReader(c.documents.first);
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
    c.acceptInReader(c.documents.single);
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
    c.acceptInReader(c.documents.single);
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
    c.acceptInReader(c.documents.single);
    await c.submit();
    expect(errors.single, isA<ConsentError>());
    expect(c.state, isA<GateConsent>());
    expect(c.agreed, isEmpty, reason: 'the check reset the form');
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
      c.acceptInReader(c.documents.single);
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
