import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/client.dart' show sdkVersion;

import 'fixtures.dart';

typedef Handler = FutureOr<http.Response> Function(http.Request req, int n);

class Recorder {
  final requests = <http.Request>[];

  MockClient client(Handler handler) => MockClient((req) async {
    requests.add(req);
    return handler(req, requests.length);
  });

  Map<String, dynamic> json(int i) =>
      jsonDecode(requests[i].body) as Map<String, dynamic>;
}

http.Response ok(Object body, [int status = 200]) => http.Response(
  js(body),
  status,
  headers: {'content-type': 'application/json; charset=utf-8'},
);

void main() {
  late Recorder rec;
  setUp(() => rec = Recorder());

  ConsentClient fixed(Handler h, {Duration? timeout}) => ConsentClient(
    baseUrl: 'https://consent.example.com/',
    token: 'oc_ct_fixed',
    timeout: timeout ?? const Duration(seconds: 5),
    httpClient: rec.client(h),
  );

  test('checkGate request shape and decoding', () async {
    final c = fixed(
      (_, _) => ok(gate('consent_required', pending: [doc('terms')])),
    );
    final res = await c.checkGate('sign up/ü', language: 'tr');

    final r = rec.requests.single;
    expect(r.method, 'POST');
    expect(
      r.url.toString(),
      'https://consent.example.com/v1/client/gates/sign%20up%2F%C3%BC/check',
    );
    expect(r.headers['Authorization'], 'Bearer oc_ct_fixed');
    expect(r.headers['Content-Type'], startsWith('application/json'));
    expect(rec.json(0), {'language': 'tr'});

    expect(res.decision, Decision.consentRequired);
    expect(isAllowed(res), isFalse);
    expect(res.customer, 'user-42');
    expect(res.mode, GateMode.test);
    expect(res.checkedAt, '2026-01-02T00:00:00Z');
    final d = res.pending.single;
    expect(d.document, 'terms');
    expect(d.documentId, 'd-terms');
    expect(d.versionId, 'terms-v1');
    expect(d.version, 2);
    expect(d.acceptedVersion, 1);
    expect(d.effectiveAt, '2026-01-01T00:00:00Z');
    expect(d.bodyHtml, '<p>text</p>');
    expect(d.sha256, 'sha-terms-v1');
    expect(d.required, isTrue);
  });

  test('checkGate sends an empty language by default', () async {
    final res = await fixed((_, _) => ok(gate('allow'))).checkGate('signup');
    expect(isAllowed(res), isTrue);
    expect(rec.json(0), {'language': ''});
  });

  test('decodes null times and missing optional fields', () {
    final d = ConsentDocument.fromJson(
      {
        ...doc('t'),
        'effective_at': null,
        'published_at': null,
        'backdated': true,
      }..removeWhere((k, _) => k == 'body_html' || k == 'accepted_version'),
    );
    expect(d.effectiveAt, isNull);
    expect(d.bodyHtml, isNull);
    expect(d.acceptedVersion, isNull);
    expect(d.backdated, isTrue);
  });

  test('an unknown decision is not allowed', () async {
    final res = await fixed((_, _) => ok(gate('maybe'))).checkGate('signup');
    expect(res.decision.value, 'maybe');
    expect(isAllowed(res), isFalse);
    expect(isAllowed(null), isFalse);
  });

  test('record body field names and idempotency key', () async {
    final c = fixed((_, _) => ok(receipt(gate: gate('allow')), 201));
    final r = await c.record(
      gate: 'signup',
      language: 'en',
      decisions: const [
        DecisionInput(
          document: 'terms',
          versionId: 'v2',
          sha256: 'abc',
          action: DecisionAction.accept,
        ),
        DecisionInput(
          document: 'news',
          versionId: 'v9',
          sha256: 'def',
          action: DecisionAction.decline,
        ),
      ],
      metadata: {'screen': 'signup', 'step': 2, 'ok': true},
    );
    expect(rec.requests.single.url.path, '/v1/client/consents');
    final body = rec.json(0);
    expect(body.keys.toSet(), {
      'gate',
      'language',
      'decisions',
      'idempotency_key',
      'metadata',
    });
    expect(body['decisions'], [
      {
        'document': 'terms',
        'version_id': 'v2',
        'sha256': 'abc',
        'action': 'accept',
      },
      {
        'document': 'news',
        'version_id': 'v9',
        'sha256': 'def',
        'action': 'decline',
      },
    ]);
    expect(
      body['idempotency_key'],
      matches(
        RegExp(
          r'^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$',
        ),
      ),
    );
    expect(body['metadata'], {'screen': 'signup', 'step': 2, 'ok': true});
    expect(r.events.single.seq, 7);
    expect(r.events.single.action, EventAction.accepted);
    expect(r.replayed, isFalse);
    expect(isAllowed(r.gate), isTrue);
  });

  test('record omits unset fields and keeps a given key', () async {
    final r = await fixed(
      (_, _) => ok(receipt()),
    ).record(decisions: const [], idempotencyKey: 'my-key');
    expect(rec.json(0), {'decisions': <Object>[], 'idempotency_key': 'my-key'});
    expect(r.gate, isNull);
  });

  test('a body JSON cannot hold is bad_request and nothing is sent', () async {
    final c = fixed((_, _) => ok(receipt()));
    await expectLater(
      c.record(decisions: const [], metadata: {'at': DateTime.utc(2026)}),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 0)
            .having((e) => e.code, 'code', 'bad_request'),
      ),
    );
    expect(rec.requests, isEmpty);
  });

  test('withdraw', () async {
    await fixed(
      (_, _) => ok(receipt(), 201),
    ).withdraw(document: 'news', metadata: {'from': 'settings'});
    expect(rec.requests.single.url.path, '/v1/client/consents/withdraw');
    final body = rec.json(0);
    expect(body.keys.toSet(), {'document', 'idempotency_key', 'metadata'});
    expect(body['document'], 'news');
  });

  test('status is a GET without a body', () async {
    final status = await fixed(
      (_, _) => ok({
        'customer': {'id': 'user-42'},
      }),
    ).status();
    final r = rec.requests.single;
    expect(r.method, 'GET');
    expect(r.url.path, '/v1/client/status');
    expect(r.headers.containsKey('Content-Type'), isFalse);
    expect(r.body, isEmpty);
    expect(status, {
      'customer': {'id': 'user-42'},
    });
  });

  test('maps an error answer and does not retry a 4xx', () async {
    final c = fixed(
      (_, _) => ok({
        'error': {
          'code': 'version_mismatch',
          'message': 'the shown version is no longer in effect',
          'details': {'document': 'terms', 'index': 1},
        },
      }, 409),
    );
    await expectLater(
      c.record(decisions: const []),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 409)
            .having((e) => e.code, 'code', 'version_mismatch')
            .having(
              (e) => e.message,
              'message',
              'the shown version is no longer in effect',
            )
            .having((e) => e.details, 'details', {
              'document': 'terms',
              'index': 1,
            }),
      ),
    );
    expect(rec.requests, hasLength(1));
  });

  test('never follows a redirect; a 3xx is an error', () async {
    final c = fixed(
      (_, _) => http.Response(
        '',
        302,
        headers: {'location': 'https://elsewhere.example.com/'},
      ),
    );
    await expectLater(
      c.status(),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 302)
            .having((e) => e.code, 'code', 'redirect'),
      ),
    );
    expect(rec.requests.single.followRedirects, isFalse);
    expect(rec.requests, hasLength(1), reason: 'a redirect is not retried');
  });

  test('an error without a JSON body is http_error', () async {
    final c = fixed(
      (_, _) => http.Response('<html>oops</html>', 500, reasonPhrase: 'Oops'),
    );
    await expectLater(
      c.checkGate('signup'),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 500)
            .having((e) => e.code, 'code', 'http_error')
            .having((e) => e.message, 'message', 'Oops'),
      ),
    );
    expect(rec.requests, hasLength(1), reason: 'a 500 is not retried');
  });

  for (final status in [502, 503, 504]) {
    test('retries once on $status with the same idempotency key', () async {
      final c = fixed(
        (_, n) => n == 1 ? http.Response('', status) : ok(receipt()),
      );
      await c.record(decisions: const []);
      expect(rec.requests, hasLength(2));
      expect(rec.json(0)['idempotency_key'], rec.json(1)['idempotency_key']);
    });
  }

  test('gives up after the second failure', () async {
    final c = fixed((_, _) => http.Response('', 503));
    await expectLater(
      c.checkGate('signup'),
      throwsA(isA<ConsentError>().having((e) => e.status, 'status', 503)),
    );
    expect(rec.requests, hasLength(2));
  });

  test('retries once on a network error', () async {
    final c = fixed(
      (_, n) => n == 1
          ? throw http.ClientException('connection reset')
          : ok(gate('allow')),
    );
    expect(isAllowed(await c.checkGate('signup')), isTrue);
    expect(rec.requests, hasLength(2));
  });

  test('times out each attempt and retries once', () async {
    final c = fixed((_, n) async {
      if (n == 1) await Future<void>.delayed(const Duration(milliseconds: 300));
      return ok(gate('allow'));
    }, timeout: const Duration(milliseconds: 50));
    expect(isAllowed(await c.checkGate('signup')), isTrue);
    expect(rec.requests, hasLength(2));
  });

  test('a timeout on both attempts throws', () async {
    final c = fixed((_, _) async {
      await Future<void>.delayed(const Duration(milliseconds: 300));
      return ok(gate('allow'));
    }, timeout: const Duration(milliseconds: 50));
    await expectLater(
      c.checkGate('signup'),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 0)
            .having((e) => e.code, 'code', 'timeout'),
      ),
    );
    expect(rec.requests, hasLength(2));
  });

  test('a network error twice is a network ConsentError', () async {
    final c = fixed((_, _) => throw http.ClientException('offline'));
    await expectLater(
      c.checkGate('signup'),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 0)
            .having((e) => e.code, 'code', 'network'),
      ),
    );
    expect(rec.requests, hasLength(2));
  });

  test('sends a User-Agent with the SDK version', () async {
    final c = fixed((_, _) => ok(gate('allow')));
    await c.checkGate('signup');
    expect(
      rec.requests.single.headers['User-Agent'],
      'openconsentry-flutter/$sdkVersion',
    );
  });

  test('the SDK version matches pubspec.yaml', () {
    final pubspec = File('pubspec.yaml').readAsStringSync();
    expect(pubspec, contains('\nversion: $sdkVersion\n'));
  });

  test('close leaves a passed-in http client open', () async {
    final c = fixed((_, _) => ok(gate('allow')))..close();
    expect(isAllowed(await c.checkGate('signup')), isTrue);
  });

  test('a provider token is cached and refreshed once on 401', () async {
    var calls = 0;
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async => 'oc_ct_${++calls}',
      httpClient: rec.client(
        (req, n) => req.headers['Authorization'] == 'Bearer oc_ct_1' && n == 2
            ? http.Response('', 401)
            : ok(gate('allow')),
      ),
    );
    await c.checkGate('signup');
    await c.checkGate('signup');
    expect(rec.requests.map((r) => r.headers['Authorization']), [
      'Bearer oc_ct_1',
      'Bearer oc_ct_1',
      'Bearer oc_ct_2',
    ]);
    expect(calls, 2);
  });

  test('concurrent calls share one token fetch', () async {
    var calls = 0;
    final release = Completer<void>();
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async {
        calls++;
        await release.future;
        return 'oc_ct_$calls';
      },
      httpClient: rec.client((_, _) => ok(gate('allow'))),
    );
    final all = Future.wait([c.checkGate('a'), c.checkGate('b'), c.status()]);
    release.complete();
    await all;
    expect(calls, 1);
    await c.checkGate('c');
    expect(calls, 1, reason: 'the token is cached');
  });

  test('concurrent 401s refresh the token once', () async {
    var calls = 0;
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async {
        await Future<void>.delayed(const Duration(milliseconds: 10));
        return 'oc_ct_${++calls}';
      },
      httpClient: rec.client(
        (req, _) => req.headers['Authorization'] == 'Bearer oc_ct_1'
            ? http.Response('', 401)
            : ok(gate('allow')),
      ),
    );
    await c.status(); // the first token is fetched (and refused once)
    expect(calls, 2);
    rec.requests.clear();
    calls = 0;
    final d = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async {
        await Future<void>.delayed(const Duration(milliseconds: 10));
        return 'oc_ct_${++calls}';
      },
      httpClient: rec.client(
        (req, _) => req.headers['Authorization'] == 'Bearer oc_ct_1'
            ? http.Response('', 401)
            : ok(gate('allow')),
      ),
    );
    await d.status();
    await Future.wait([d.checkGate('a'), d.checkGate('b')]);
    expect(calls, 2, reason: 'only the token the server refused is replaced');
  });

  test('a token provider that hangs fails with its own timeout', () async {
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () => Completer<String>().future,
      tokenTimeout: const Duration(milliseconds: 20),
      httpClient: rec.client((_, _) => ok(gate('allow'))),
    );
    await expectLater(
      c.checkGate('signup'),
      throwsA(
        isA<ConsentError>()
            .having((e) => e.status, 'status', 0)
            .having((e) => e.code, 'code', 'timeout'),
      ),
    );
    expect(rec.requests, isEmpty);
  });

  group('only client tokens are sent', () {
    Matcher invalidToken() => throwsA(
      isA<ConsentError>()
          .having((e) => e.status, 'status', 0)
          .having((e) => e.code, 'code', 'invalid_token')
          .having((e) => e.message, 'message', isNot(contains('oc_live_x'))),
    );

    test('a fixed secret key is refused before any request', () async {
      final c = ConsentClient(
        baseUrl: 'https://consent.example.com',
        token: 'oc_live_x',
        httpClient: rec.client((_, _) => ok(gate('allow'))),
      );
      await expectLater(c.checkGate('signup'), invalidToken());
      expect(rec.requests, isEmpty);
    });

    test('a provider token that is not a client token is refused', () async {
      var calls = 0;
      final c = ConsentClient.withTokenProvider(
        baseUrl: 'https://consent.example.com',
        tokenProvider: () async {
          calls++;
          return 'oc_live_x';
        },
        httpClient: rec.client((_, _) => ok(gate('allow'))),
      );
      await expectLater(c.checkGate('signup'), invalidToken());
      expect(calls, 1, reason: 'not retried');
      expect(rec.requests, isEmpty);
    });
  });

  test('a second 401 is final', () async {
    var calls = 0;
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async => 'oc_ct_${++calls}',
      httpClient: rec.client((_, _) => http.Response('', 401)),
    );
    await expectLater(
      c.checkGate('signup'),
      throwsA(isA<ConsentError>().having((e) => e.status, 'status', 401)),
    );
    expect(rec.requests, hasLength(2));
    expect(calls, 2);
  });

  test('a fixed token is not refreshed on 401', () async {
    final c = fixed((_, _) => http.Response('', 401));
    await expectLater(c.checkGate('signup'), throwsA(isA<ConsentError>()));
    expect(rec.requests, hasLength(1));
  });

  test(
    'a provider error is token_provider with the cause, not retried',
    () async {
      var calls = 0;
      final c = ConsentClient.withTokenProvider(
        baseUrl: 'https://consent.example.com',
        tokenProvider: () async {
          calls++;
          throw StateError('signed out');
        },
        httpClient: rec.client((_, _) => ok(gate('allow'))),
      );
      await expectLater(
        c.checkGate('signup'),
        throwsA(
          isA<ConsentError>()
              .having((e) => e.status, 'status', 0)
              .having((e) => e.code, 'code', 'token_provider')
              .having((e) => e.cause, 'cause', isA<StateError>()),
        ),
      );
      expect(calls, 1);
      expect(rec.requests, isEmpty);
    },
  );

  test('a provider network error is retried once', () async {
    var calls = 0;
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async {
        if (++calls == 1) throw http.ClientException('connection reset');
        return 'oc_ct_$calls';
      },
      httpClient: rec.client((_, _) => ok(gate('allow'))),
    );
    expect(isAllowed(await c.checkGate('signup')), isTrue);
    expect(calls, 2);
    expect(rec.requests.single.headers['Authorization'], 'Bearer oc_ct_2');
  });

  test('a provider network error twice is final', () async {
    var calls = 0;
    final c = ConsentClient.withTokenProvider(
      baseUrl: 'https://consent.example.com',
      tokenProvider: () async {
        calls++;
        throw http.ClientException('offline');
      },
      httpClient: rec.client((_, _) => ok(gate('allow'))),
    );
    await expectLater(
      c.checkGate('signup'),
      throwsA(isA<ConsentError>().having((e) => e.code, 'code', 'network')),
    );
    expect(calls, 2);
  });

  Matcher badResponse() => throwsA(
    isA<ConsentError>()
        .having((e) => e.status, 'status', 0)
        .having((e) => e.code, 'code', 'bad_response'),
  );

  test('a body that does not decode is bad_response, not retried', () async {
    final c = fixed((_, _) => http.Response('not json', 200));
    await expectLater(c.checkGate('signup'), badResponse());
    expect(rec.requests, hasLength(1));
  });

  test('an empty body is bad_response', () async {
    final c = fixed((_, _) => http.Response('', 200));
    await expectLater(c.record(decisions: const []), badResponse());
    await expectLater(c.status(), badResponse());
  });

  test('a body of the wrong shape is bad_response, not a TypeError', () async {
    final c = fixed((_, _) => ok({'decision': 42}));
    await expectLater(c.checkGate('signup'), badResponse());
    final list = fixed((_, _) => ok([1, 2]));
    await expectLater(list.status(), badResponse());
  });

  group('base URL', () {
    ConsentClient make(String url, {bool insecure = false}) => ConsentClient(
      baseUrl: url,
      token: 'oc_ct_test',
      allowInsecureHttp: insecure,
    );

    Matcher invalidBaseUrl([Object? message = anything]) => throwsA(
      isA<ConsentError>()
          .having((e) => e.status, 'status', 0)
          .having((e) => e.code, 'code', 'invalid_base_url')
          .having((e) => e.message, 'message', message),
    );

    test('plain http is refused for a remote host', () {
      expect(
        () => make('http://consent.example.com'),
        invalidBaseUrl(contains('https')),
      );
      expect(
        () => ConsentClient.withTokenProvider(
          baseUrl: 'http://consent.example.com',
          tokenProvider: () async => 'oc_ct_test',
        ),
        invalidBaseUrl(),
      );
      expect(() => make('ftp://consent.example.com'), invalidBaseUrl());
      expect(() => make('consent.example.com'), invalidBaseUrl());
    });

    test('https, loopback http and the opt-in are accepted', () {
      make('https://consent.example.com');
      make('http://localhost:8080');
      make('http://127.0.0.1:8080/');
      make('http://[::1]:8080');
      make('http://consent.internal', insecure: true);
      ConsentClient.withTokenProvider(
        baseUrl: 'http://consent.internal',
        tokenProvider: () async => 'oc_ct_test',
        allowInsecureHttp: true,
      );
    });
  });

  group('response size', () {
    const limit = 16 << 20;

    ConsentClient streaming(int size, {bool announce = false}) => ConsentClient(
      baseUrl: 'https://consent.example.com',
      token: 'oc_ct_test',
      httpClient: MockClient.streaming((req, _) async {
        Stream<List<int>> chunks() async* {
          const chunk = 1 << 20;
          for (var sent = 0; sent < size; sent += chunk) {
            yield List<int>.filled(
              sent + chunk > size ? size - sent : chunk,
              0x20,
            );
          }
        }

        return http.StreamedResponse(
          chunks(),
          200,
          contentLength: announce ? size : null,
        );
      }),
    );

    test('a body over 16 MiB is bad_response', () async {
      await expectLater(
        streaming(limit + 1).checkGate('signup'),
        badResponse(),
      );
    });

    test('an announced body over 16 MiB fails before reading', () async {
      await expectLater(
        streaming(limit + 1, announce: true).checkGate('signup'),
        badResponse(),
      );
    });
  });
}
