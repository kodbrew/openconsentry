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
    readerViewBuilder = (context, html, onEnd) {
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

    pending.complete(
      http.Response(
        js({...doc('privacy', category: 'notice'), 'title': 'Full privacy'}),
        200,
      ),
    );
    await settle(tester);
    expect(find.text('Full privacy'), findsOneWidget);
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

  testWidgets('the close label and accent come from the caller', (
    tester,
  ) async {
    await pumpApp(
      tester,
      makeClient(),
      labels: ConsentLabels.tr,
      accent: const Color(0xFF008060),
    );
    await tester.tap(find.text('open'));
    await settle(tester);
    expect(
      tester.widget<Text>(find.text('Kapat')).style!.color,
      const Color(0xFF008060),
    );
  });

  testWidgets('a failed fetch shows no reader and reports the error', (
    tester,
  ) async {
    final client = makeClient();
    final errors = <Object>[];
    answer = (_) => http.Response('', 404);
    await pumpApp(tester, client, errors: errors);

    await tester.tap(find.text('open'));
    await settle(tester);
    expect(errors.single, isA<ConsentError>());
    expect(find.text('Close'), findsNothing);
    expect(client.openedDocuments, isEmpty);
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
      expect(page, contains('background:#111'));
      expect(page, isNot(contains('prefers-color-scheme')));
    });

    testWidgets('light theme on a dark platform', (tester) async {
      tester.platformDispatcher.platformBrightnessTestValue = Brightness.dark;
      addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
      final page = await openIn(tester, ThemeData.light());
      expect(page, contains('color-scheme:light'));
      expect(page, contains('background:#fff'));
      expect(page, isNot(contains('prefers-color-scheme')));
    });
  });
}
