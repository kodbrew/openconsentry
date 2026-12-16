import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/reader.dart';

import 'fixtures.dart';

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
      if (next is http.Response) return next;
      return http.Response(js(next), 200);
    }),
  );
}

void main() {
  late Server server;
  setUp(() {
    server = Server();
    // A web view needs a device; this stand-in reaches the end on a tap.
    readerViewBuilder = (context, html, onEnd) => Center(
      child: TextButton(onPressed: onEnd, child: const Text('reach end')),
    );
  });

  Future<void> pumpGate(
    WidgetTester tester, {
    ConsentLabels labels = ConsentLabels.en,
    List<Object>? errors,
    List<Receipt?>? receipts,
  }) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: ConsentGate(
            client: server.client(),
            gate: 'signup',
            labels: labels,
            onError: (e) => errors?.add(e),
            onAllow: (_, r) => receipts?.add(r),
            child: const Text('protected'),
          ),
        ),
      ),
    );
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    await tester.pump(const Duration(seconds: 1)); // route animations
  }

  testWidgets('loading, read, accept, continue, allowed', (tester) async {
    final receipts = <Receipt?>[];
    server.checks.add(gate('consent_required', pending: [doc('terms')]));
    server.records.add(receipt(gate: gate('allow')));
    await pumpGate(tester, receipts: receipts);

    expect(find.byType(CircularProgressIndicator), findsOneWidget);
    expect(find.text('protected'), findsNothing);
    await settle(tester);

    expect(find.text('Before you continue'), findsOneWidget);
    expect(find.text('Title of terms'), findsOneWidget);
    expect(find.text('Open and read the text to accept it.'), findsOneWidget);

    // Continue is disabled and the box is locked before reading.
    await tester.tap(find.text('Continue'));
    await tester.tap(find.text('Open and read the text to accept it.'));
    await settle(tester);
    expect(server.recorded, isEmpty);

    await tester.tap(find.text('Read'));
    await settle(tester);
    expect(find.text('Scroll to the end to accept'), findsOneWidget);
    await tester.tap(find.text('Scroll to the end to accept'));
    await settle(tester);
    expect(find.text('Scroll to the end to accept'), findsOneWidget);

    await tester.tap(find.text('reach end'));
    await tester.pump();
    await tester.tap(find.text('Accept'));
    await settle(tester);

    expect(find.text('reach end'), findsNothing, reason: 'reader closed');
    expect(find.text('Read again'), findsOneWidget);
    final reread = find
        .ancestor(of: find.text('Read again'), matching: find.byType(Container))
        .first;
    expect(tester.getSize(reread).height, greaterThanOrEqualTo(44));
    expect(tester.widget<Container>(reread).decoration, isNull);
    expect(find.text('I have read and accept this.'), findsOneWidget);
    expect(find.text('✓'), findsOneWidget);

    await tester.tap(find.text('Continue'));
    await settle(tester);
    expect(find.text('protected'), findsOneWidget);
    expect(server.recorded.single['decisions'], [
      {
        'document': 'terms',
        'version_id': 'terms-v1',
        'sha256': 'sha-terms-v1',
        'action': 'accept',
      },
    ]);
    expect(receipts.single, isNotNull);
  });

  testWidgets('an unticked optional document is declined', (tester) async {
    server.checks.add(
      gate(
        'consent_required',
        pending: [doc('terms')],
        optional: [doc('news', required: false)],
      ),
    );
    server.records.add(receipt(gate: gate('allow')));
    await pumpGate(tester, labels: ConsentLabels.tr);
    await settle(tester);

    expect(find.text('İsteğe bağlı'), findsOneWidget);

    // Read the optional one too, tick it, then untick it.
    await tester.tap(find.text('Oku').last);
    await settle(tester);
    await tester.tap(find.text('reach end'));
    await tester.pump();
    await tester.tap(find.text('Kapat'));
    await settle(tester);
    final optionalBox = find.text('Okudum, kabul ediyorum.');
    expect(optionalBox, findsOneWidget);
    await tester.tap(optionalBox);
    await tester.pump();
    expect(find.text('✓'), findsOneWidget);
    await tester.tap(optionalBox);
    await tester.pump();
    expect(find.text('✓'), findsNothing);

    await tester.tap(find.text('Oku'));
    await settle(tester);
    await tester.tap(find.text('reach end'));
    await tester.pump();
    await tester.tap(find.text('Kabul ediyorum'));
    await settle(tester);

    await tester.tap(find.text('Devam et'));
    await settle(tester);
    expect(find.text('protected'), findsOneWidget);
    final decisions = server.recorded.single['decisions'] as List<dynamic>;
    expect(decisions.map((d) => (d as Map)['action']), ['accept', 'decline']);
  });

  testWidgets('an error keeps the gate closed; try again checks', (
    tester,
  ) async {
    final errors = <Object>[];
    server.checks
      ..add(http.Response('', 500))
      ..add(gate('allow'));
    await pumpGate(tester, errors: errors);
    await settle(tester);

    expect(
      find.text(
        'We could not load the documents. Check your connection and try again.',
      ),
      findsOneWidget,
    );
    expect(find.text('protected'), findsNothing);
    expect(errors.single, isA<ConsentError>());

    await tester.tap(find.text('Try again'));
    await settle(tester);
    expect(find.text('protected'), findsOneWidget);
  });

  testWidgets('allow shows the child at once', (tester) async {
    server.checks.add(gate('allow'));
    await pumpGate(tester);
    await settle(tester);
    expect(find.text('protected'), findsOneWidget);
  });

  testWidgets('the reader follows the app theme, not the platform', (
    tester,
  ) async {
    final pages = <String>[];
    readerViewBuilder = (context, html, onEnd) {
      pages.add(html);
      return const SizedBox();
    };
    tester.platformDispatcher.platformBrightnessTestValue = Brightness.light;
    addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
    server.checks.add(gate('consent_required', pending: [doc('terms')]));
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: Scaffold(
          body: ConsentGate(
            client: server.client(),
            gate: 'signup',
            child: const Text('protected'),
          ),
        ),
      ),
    );
    await settle(tester);
    await tester.tap(find.text('Read'));
    await settle(tester);
    expect(pages.last, contains('color-scheme:dark'));
    expect(pages.last, contains('background:#111'));
    expect(pages.last, isNot(contains('prefers-color-scheme')));
  });

  test('reader page colours', () {
    final d = ConsentDocument.fromJson(doc('terms'));
    expect(
      readerPage(d),
      contains('<meta name="color-scheme" content="light">'),
    );
    expect(readerPage(d), contains('background:#fff'));
    expect(
      readerPage(d, dark: true),
      contains('<meta name="color-scheme" content="dark">'),
    );
    expect(readerPage(d, dark: true), contains('a{color:#8fb0ff}'));
  });

  test('reader navigation', () {
    expect(readerNavigation('about:blank'), ReaderNavigation.allow);
    expect(readerNavigation('about:blank#s2'), ReaderNavigation.allow);
    expect(readerNavigation('https://x.test'), ReaderNavigation.openExternally);
    expect(readerNavigation('HTTP://x.test'), ReaderNavigation.openExternally);
    expect(readerNavigation('mailto:a@b.c'), ReaderNavigation.openExternally);
    expect(readerNavigation('tel:+90'), ReaderNavigation.openExternally);
    expect(readerNavigation('javascript:alert(1)'), ReaderNavigation.block);
    expect(readerNavigation('data:text/html,x'), ReaderNavigation.block);
    expect(readerNavigation('file:///etc/passwd'), ReaderNavigation.block);
    expect(readerNavigation('intent://x'), ReaderNavigation.block);
    expect(readerNavigation('about:srcdoc'), ReaderNavigation.block);
  });

  test('reader page escapes the title and keeps the body', () {
    final d = ConsentDocument.fromJson({
      ...doc('terms'),
      'title': '<b>"T&C"</b>',
      'language': 'tr"',
    });
    final page = readerPage(d);
    expect(page, contains('<h1>&lt;b&gt;&quot;T&amp;C&quot;&lt;/b&gt;</h1>'));
    expect(page, contains('lang="tr&quot;"'));
    expect(page, contains('<p>text</p>'));
    expect(page, contains("window.OpenConsentry.postMessage('end')"));
  });

  group('when the client or gate changes', () {
    /// A client whose checks come from [answer], counting the gates asked.
    ConsentClient clientFor(
      Future<http.Response> Function(String gate) answer,
      List<String> asked,
    ) => ConsentClient(
      baseUrl: 'https://consent.example.com',
      token: 't',
      httpClient: MockClient((req) {
        final gate = req.url.pathSegments[req.url.pathSegments.length - 2];
        asked.add(gate);
        return answer(gate);
      }),
    );

    Widget app(ConsentClient client, String gate, List<String> builds) =>
        MaterialApp(
          home: Scaffold(
            body: ConsentGate(
              client: client,
              gate: gate,
              child: Builder(
                builder: (_) {
                  builds.add(gate);
                  return const Text('protected');
                },
              ),
            ),
          ),
        );

    Future<http.Response> allow(String _) async =>
        http.Response(js(gate('allow')), 200);

    testWidgets('the child is not built for a new client before its check', (
      tester,
    ) async {
      final builds = <String>[];
      final asked = <String>[];
      await tester.pumpWidget(app(clientFor(allow, asked), 'signup', builds));
      await tester.pump();
      expect(find.text('protected'), findsOneWidget);

      builds.clear();
      final late = Completer<http.Response>();
      final other = clientFor((_) => late.future, asked);
      await tester.pumpWidget(app(other, 'signup', builds));
      expect(builds, isEmpty, reason: 'the old allow is not shown');
      expect(find.text('protected'), findsNothing);

      late.complete(
        http.Response(
          js(gate('consent_required', pending: [doc('terms')])),
          200,
        ),
      );
      await tester.pump();
      expect(builds, isEmpty);
      expect(asked, ['signup', 'signup']);
    });

    testWidgets('returning to a gate checks it again', (tester) async {
      final builds = <String>[];
      final asked = <String>[];
      final late = Completer<http.Response>();
      final client = clientFor(
        (g) => g == 'signup' && asked.length > 1 ? late.future : allow(g),
        asked,
      );
      await tester.pumpWidget(app(client, 'signup', builds));
      await tester.pump();
      await tester.pumpWidget(app(client, 'checkout', builds));
      await tester.pump();
      builds.clear();

      await tester.pumpWidget(app(client, 'signup', builds));
      await tester.pump();
      expect(asked, ['signup', 'checkout', 'signup']);
      expect(builds, isEmpty, reason: 'no cached allow while checking');

      late.complete(http.Response(js(gate('allow')), 200));
      await tester.pump();
      await tester.pump();
      expect(builds, ['signup']);
    });
  });
}
