import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/reader.dart';

import 'fixtures.dart';

void main() {
  late List<http.Request> requests;
  late List<String> pages;
  late FutureOr<http.Response> Function(http.Request) answer;

  tearDown(() => readerViewBuilder = webReaderView);
  setUp(() {
    requests = [];
    pages = [];
    answer = (req) {
      final key = req.url.pathSegments.last;
      return http.Response(
        js({...doc(key, category: 'contract'), 'title': 'Full $key'}),
        200,
      );
    };
    // A web view needs a device; this stand-in keeps the page it got.
    readerViewBuilder = (context, html, onEnd, onProgress) {
      pages.add(html);
      return const Center(child: Text('document text'));
    };
  });

  ConsentClient makeClient() => ConsentClient(
    baseUrl: 'https://consent.example.com',
    token: 't',
    httpClient: MockClient((req) async {
      requests.add(req);
      return answer(req);
    }),
  );

  /// An app with a button that opens [key]; errors land in [errors].
  Future<void> pumpApp(
    WidgetTester tester,
    ConsentClient client, {
    String key = 'terms',
    int? version,
    String? language,
    ConsentLabels labels = ConsentLabels.en,
    ThemeData? theme,
    OpenConsentryTheme? ocTheme,
    Color? accent,
    List<Object>? errors,
  }) => tester.pumpWidget(
    MaterialApp(
      theme: theme,
      home: Builder(
        builder: (context) => Center(
          child: TextButton(
            onPressed: () => openDocument(
              context,
              client,
              key,
              version: version,
              language: language,
              labels: labels,
              theme: ocTheme,
              // ignore: deprecated_member_use, deprecated_member_use_from_same_package
              accentColor: accent,
            ).catchError((Object e) => errors?.add(e)),
            child: const Text('open'),
          ),
        ),
      ),
    ),
  );

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    await tester.pump(const Duration(seconds: 1)); // route animations
  }

  testWidgets('opens the document read-only and marks it opened once shown', (
    tester,
  ) async {
    final client = makeClient();
    final pending = Completer<http.Response>();
    answer = (_) => pending.future;
    await pumpApp(tester, client, key: 'privacy', version: 2, language: 'tr');

    await tester.tap(find.text('open'));
    await tester.pump();
    expect(requests.single.url.path, '/v1/client/documents/privacy');
    expect(requests.single.url.queryParameters, {
      'version': '2',
      'language': 'tr',
    });
    expect(client.openedDocuments, isEmpty, reason: 'not fetched yet');
    await tester.pump();
    expect(find.text('Loading…'), findsOneWidget, reason: 'shown at once');
    expect(
      find.text('Close'),
      findsOneWidget,
      reason: 'closable while loading',
    );

    pending.complete(
      http.Response(
        js({...doc('privacy', category: 'notice'), 'title': 'Full privacy'}),
        200,
      ),
    );
    await settle(tester);
    expect(find.text('Full privacy'), findsOneWidget);
    expect(find.text('VERSION 2 · ENGLISH'), findsOneWidget);
    expect(find.text('document text'), findsOneWidget);
    expect(find.text('Close'), findsOneWidget);
    expect(find.text('Accept'), findsNothing);
    expect(find.text('Scroll to the end to accept'), findsNothing);
    expect(client.openedDocuments, {'privacy'});

    await tester.tap(find.text('Close'));
    await settle(tester);
    expect(find.text('Full privacy'), findsNothing);
    expect(find.text('open'), findsOneWidget);
  });

  testWidgets('labels and theme come from the caller', (tester) async {
    await pumpApp(
      tester,
      makeClient(),
      labels: ConsentLabels.tr,
      ocTheme: OpenConsentryTheme.accent(const Color(0xFF2563EB)),
    );
    await tester.tap(find.text('open'));
    await settle(tester);
    expect(find.text('Kapat'), findsOneWidget);
    expect(find.text('SÜRÜM 2 · İNGİLİZCE'), findsOneWidget);
    expect(pages.last, contains('--oc-accent-text:#2563EB'));
  });

  testWidgets('the deprecated accentColor still sets the accent', (
    tester,
  ) async {
    await pumpApp(tester, makeClient(), accent: const Color(0xFF2563EB));
    await tester.tap(find.text('open'));
    await settle(tester);
    expect(pages.last, contains('--oc-accent-text:#2563EB'));
  });

  testWidgets('the workspace theme of the document applies; code wins', (
    tester,
  ) async {
    answer = (req) => http.Response(
      js({
        ...doc('terms', category: 'contract'),
        'theme': {
          'light': {'accent': '#7C3AED', 'surface': '#FAFAF7'},
        },
      }),
      200,
    );
    await pumpApp(
      tester,
      makeClient(),
      ocTheme: const OpenConsentryTheme(
        light: OpenConsentryColors(surface: Color(0xFFFFFFFF)),
      ),
    );
    await tester.tap(find.text('open'));
    await settle(tester);
    expect(pages.last, contains('--oc-accent-text:#7C3AED'), reason: 'server');
    expect(pages.last, contains('--oc-surface:#FFFFFF'), reason: 'code wins');
  });

  testWidgets('a failed fetch shows the error with Try again', (tester) async {
    final client = makeClient();
    final errors = <Object>[];
    answer = (_) => http.Response('', 404);
    await pumpApp(tester, client, errors: errors);

    await tester.tap(find.text('open'));
    await settle(tester);
    expect(errors.single, isA<ConsentError>());
    expect(find.text('We could not load this document.'), findsOneWidget);
    expect(find.text('Close'), findsOneWidget);
    expect(client.openedDocuments, isEmpty);

    answer = (req) => http.Response(js(doc('terms')), 200);
    await tester.tap(find.text('Try again'));
    await settle(tester);
    expect(find.text('document text'), findsOneWidget);
    expect(client.openedDocuments, {'terms'});
    expect(errors, hasLength(1), reason: 'the future completed once');
  });

  testWidgets('a document without text says so', (tester) async {
    final client = makeClient();
    answer = (req) =>
        http.Response(js({...doc('terms'), 'body_html': ' '}), 200);
    await pumpApp(tester, client);
    await tester.tap(find.text('open'));
    await settle(tester);
    expect(find.text('This document has no text yet.'), findsOneWidget);
    expect(pages, isEmpty);
  });

  group('the reader follows the app theme, not the platform', () {
    Future<String> openIn(WidgetTester tester, ThemeData theme) async {
      await pumpApp(tester, makeClient(), theme: theme);
      await tester.tap(find.text('open'));
      await settle(tester);
      expect(find.text('Close'), findsOneWidget);
      return pages.last;
    }

    testWidgets('dark theme on a light platform', (tester) async {
      tester.platformDispatcher.platformBrightnessTestValue = Brightness.light;
      addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
      final page = await openIn(tester, ThemeData.dark());
      expect(page, contains('color-scheme:dark'));
      expect(page, contains('--oc-surface:#151A2E'));
      expect(page, isNot(contains('prefers-color-scheme')));
    });

    testWidgets('light theme on a dark platform', (tester) async {
      tester.platformDispatcher.platformBrightnessTestValue = Brightness.dark;
      addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
      final page = await openIn(tester, ThemeData.light());
      expect(page, contains('color-scheme:light'));
      expect(page, contains('--oc-surface:#FFFFFF'));
      expect(page, isNot(contains('prefers-color-scheme')));
    });
  });
}
