import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:openconsentry_flutter/openconsentry_flutter.dart';
import 'package:openconsentry_flutter/src/consent_gate.dart';
import 'package:openconsentry_flutter/src/reader.dart';
import 'package:openconsentry_flutter/src/theme.dart';
import 'package:openconsentry_flutter/src/ui.dart';

import 'fixtures.dart';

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
      if (next is http.Response) return next;
      if (next is Future<http.Response>) return next;
      return http.Response(js(next), 200);
    }),
  );
}

void main() {
  late Server server;
  tearDown(() => readerViewBuilder = webReaderView);
  setUp(() {
    server = Server();
    // A web view needs a device; this stand-in reaches the end on a tap.
    readerViewBuilder = (context, html, onEnd, onProgress) => Center(
      child: TextButton(onPressed: onEnd, child: const Text('reach end')),
    );
  });

  Future<void> pumpGate(
    WidgetTester tester, {
    ConsentLabels labels = ConsentLabels.en,
    bool? requireScrollToEnd,
    OpenConsentryTheme? theme,
    ThemeData? appTheme,
    Size? size,
    List<Object>? errors,
    List<Receipt?>? receipts,
  }) async {
    if (size != null) {
      tester.view.physicalSize = size * tester.view.devicePixelRatio;
      addTearDown(tester.view.resetPhysicalSize);
    }
    await tester.pumpWidget(
      MaterialApp(
        theme: appTheme,
        home: Scaffold(
          body: ConsentGate(
            client: server.client(),
            gate: 'signup',
            labels: labels,
            requireScrollToEnd: requireScrollToEnd,
            theme: theme,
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
    server.checks.add(
      gate(
        'consent_required',
        pending: [doc('terms')],
        extra: {'require_scroll_to_end': true},
      ),
    );
    server.records.add(receipt(gate: gate('allow')));
    await pumpGate(tester, receipts: receipts);

    expect(find.text('Loading documents…'), findsOneWidget);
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
    expect(find.text('Read'), findsOneWidget, reason: 'the ✓ Read mark');
    final reread = find
        .ancestor(of: find.text('Read again'), matching: find.byType(Pressable))
        .first;
    expect(tester.getSize(reread).height, greaterThanOrEqualTo(48));
    expect(find.text('I have read and accept this.'), findsOneWidget);
    expect(tester.widget<CheckBox>(find.byType(CheckBox)).checked, isTrue);
    expect(find.text('1 of 1 required accepted'), findsOneWidget);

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

  testWidgets('a required document without text can be accepted', (
    tester,
  ) async {
    server.checks.add(
      gate(
        'consent_required',
        pending: [
          {...doc('terms'), 'body_html': ' '},
        ],
        extra: {'require_scroll_to_end': true},
      ),
    );
    server.records.add(receipt(gate: gate('allow')));
    await pumpGate(tester);
    await settle(tester);
    await tester.tap(find.text('Read'));
    await settle(tester);
    expect(find.text('This document has no text yet.'), findsOneWidget);
    await tester.tap(find.text('Accept'));
    await settle(tester);
    await tester.tap(find.text('Continue'));
    await settle(tester);
    expect(find.text('protected'), findsOneWidget);
  });

  testWidgets('the reader closes with the gate', (tester) async {
    final show = ValueNotifier(true);
    server.checks.add(gate('consent_required', pending: [doc('terms')]));
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: ValueListenableBuilder(
            valueListenable: show,
            builder: (context, on, _) => on
                ? ConsentGate(
                    client: server.client(),
                    gate: 'signup',
                    child: const Text('protected'),
                  )
                : const Text('gone'),
          ),
        ),
      ),
    );
    await settle(tester);
    await tester.tap(find.text('Read'));
    await settle(tester);
    expect(find.text('reach end'), findsOneWidget);
    show.value = false;
    await settle(tester);
    expect(find.text('reach end'), findsNothing);
    expect(find.text('gone'), findsOneWidget);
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

    expect(find.text('İSTEĞE BAĞLI'), findsOneWidget);
    expect(
      find.text('1 zorunlu metinden 0 tanesi kabul edildi'),
      findsOneWidget,
    );

    // Read the optional one too, tick it, then untick it.
    await tester.ensureVisible(find.text('Oku').last);
    await tester.pump();
    await tester.tap(find.text('Oku').last);
    await settle(tester);
    await tester.tap(find.text('reach end'));
    await tester.pump();
    await tester.tap(find.text('Kapat'));
    await settle(tester);
    final optionalBox = find.text('Okudum, kabul ediyorum.').last;
    await tester.ensureVisible(optionalBox);
    await tester.pump();
    await tester.tap(optionalBox);
    await tester.pump();
    bool ticked() =>
        tester.widgetList<CheckBox>(find.byType(CheckBox)).last.checked;
    expect(ticked(), isTrue);
    await tester.tap(optionalBox);
    await tester.pump();
    expect(ticked(), isFalse);

    await tester.ensureVisible(find.text('Oku'));
    await tester.pump();
    await tester.tap(find.text('Oku'));
    await settle(tester);
    await tester.tap(find.text('Kabul ediyorum'));
    await settle(tester);

    await tester.tap(find.text('Devam'));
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

    expect(find.text('We could not load the documents.'), findsOneWidget);
    expect(find.text('Check your connection and try again.'), findsOneWidget);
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
    readerViewBuilder = (context, html, onEnd, onProgress) {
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
    expect(pages.last, contains('--oc-surface:#151A2E'));
    expect(pages.last, isNot(contains('prefers-color-scheme')));
  });

  test('reader page colours come from the theme', () {
    final d = ConsentDocument.fromJson(doc('terms'));
    final light = readerPage(d);
    expect(light, contains('color-scheme:light'));
    expect(light, contains('--oc-surface:#FFFFFF'));
    expect(light, contains('--oc-text:#18203A'));
    expect(light, contains('--oc-accent-text:#0E7A6D'));
    final dark = readerPage(
      d,
      theme: resolveTheme(null, null, Brightness.dark, warn: false),
      textScale: 1.5,
    );
    expect(dark, contains('color-scheme:dark'));
    expect(dark, contains('--oc-surface:#151A2E'));
    expect(dark, contains('--oc-accent-text:#3FB9A7'));
    expect(dark, contains('calc(16px * 1.500)'));
  });

  test('reader page font: a safe family name only', () {
    final d = ConsentDocument.fromJson(doc('terms'));
    String page(String family) => readerPage(
      d,
      theme: resolveTheme(
        OpenConsentryTheme(fontFamily: family),
        null,
        Brightness.light,
        warn: false,
      ),
    );
    expect(
      page('Inter'),
      contains('font:400 1rem/1.625 "Inter", -apple-system'),
    );
    expect(page('x";}body{'), contains('font:400 1rem/1.625 -apple-system'));
  });

  test('reader messages: progress and end', () {
    var ends = 0;
    final seen = <double>[];
    handleReaderMessage('p:40', () => ends++, seen.add);
    handleReaderMessage('p:x', () => ends++, seen.add);
    handleReaderMessage('end', () => ends++, seen.add);
    handleReaderMessage('p:100', () => ends++, seen.add);
    expect(seen, [0.4, 1.0]);
    expect(ends, 1);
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

  test('reader page allows only its own script', () {
    final html = readerPage(
      ConsentDocument.fromJson(doc('terms')),
      nonce: 'n0nce',
    );
    expect(
      html,
      contains(
        "content=\"default-src 'none'; style-src 'unsafe-inline'; "
        "img-src https: data:; script-src 'nonce-n0nce'\"",
      ),
    );
    expect(html, contains('<script nonce="n0nce">'));
    final d = ConsentDocument.fromJson(doc('terms'));
    expect(readerPage(d), readerPage(d), reason: 'a rebuild keeps the page');
  });

  test('reader page escapes the title and keeps the body', () {
    final d = ConsentDocument.fromJson({
      ...doc('terms'),
      'title': '<b>"T&C"</b>',
      'language': 'tr"',
    });
    final page = readerPage(d);
    expect(page, isNot(contains('T&C')), reason: 'the title is in the header');
    expect(page, contains('lang="tr&quot;"'));
    expect(page, contains('<main><p>text</p></main>'));
    expect(page, contains('<div id="oc-end" aria-hidden="true"></div>'));
    expect(page, contains('h=window.OpenConsentry'));
    expect(page, contains("h.postMessage('end')"));
  });

  group('reading to the end', () {
    Future<void> openTerms(WidgetTester tester) async {
      await settle(tester);
      await tester.tap(find.text('Read'));
      await settle(tester);
    }

    testWidgets('off: opening unlocks the box and Accept is ready at once', (
      tester,
    ) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      server.records.add(receipt(gate: gate('allow')));
      await pumpGate(tester);
      await openTerms(tester);
      expect(find.text('Scroll to the end to accept'), findsNothing);
      await tester.tap(find.text('Accept'));
      await settle(tester);
      expect(tester.widget<CheckBox>(find.byType(CheckBox)).checked, isTrue);
      await tester.tap(find.text('Continue'));
      await settle(tester);
      expect(server.recorded.single['presentation'], {
        'method': 'explicit',
        'opened_documents': ['terms'],
        'scrolled_documents': <String>[],
        'scroll_required': false,
      });
    });

    testWidgets('off: closing the reader unlocks the box too', (tester) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(tester);
      await openTerms(tester);
      await tester.tap(find.text('Close'));
      await settle(tester);
      expect(find.text('Open and read the text to accept it.'), findsNothing);
      await tester.tap(find.text('I have read and accept this.'));
      await tester.pump();
      expect(tester.widget<CheckBox>(find.byType(CheckBox)).checked, isTrue);
    });

    testWidgets('the screen option overrides the gate setting', (tester) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      server.records.add(receipt(gate: gate('allow')));
      await pumpGate(tester, requireScrollToEnd: true);
      await openTerms(tester);
      expect(find.text('Scroll to the end to accept'), findsOneWidget);
      await tester.tap(find.text('Close'));
      await settle(tester);
      expect(
        find.text('Open and read the text to accept it.'),
        findsOneWidget,
        reason: 'opened but not read to the end',
      );
      await tester.tap(find.text('Read'));
      await settle(tester);
      await tester.tap(find.text('reach end'));
      await tester.pump();
      await tester.tap(find.text('Accept'));
      await settle(tester);
      await tester.tap(find.text('Continue'));
      await settle(tester);
      expect(server.recorded.single['presentation'], {
        'method': 'explicit',
        'opened_documents': ['terms'],
        'scrolled_documents': ['terms'],
        'scroll_required': true,
      });
    });

    testWidgets('false wins over a gate that requires it', (tester) async {
      server.checks.add(
        gate(
          'consent_required',
          pending: [doc('terms')],
          extra: {'require_scroll_to_end': true},
        ),
      );
      await pumpGate(tester, requireScrollToEnd: false);
      await openTerms(tester);
      expect(find.text('Accept'), findsOneWidget);
    });

    // Reading to the end is evidence, so the reader never starts a new open
    // where an earlier one stopped: every open starts at the top with no
    // progress and Accept locked, for the same document after a partial read,
    // after reaching the end, and for another document.
    testWidgets('every reader open starts at the top with no progress and '
        'Accept locked', (tester) async {
      readerViewBuilder = (context, html, onEnd, onProgress) =>
          _ScrollingText(onEnd: onEnd, onProgress: onProgress);
      server.checks.add(
        gate(
          'consent_required',
          pending: [doc('terms'), doc('privacy')],
          extra: {'require_scroll_to_end': true},
        ),
      );
      await pumpGate(tester);
      await settle(tester);

      double bar() => tester
          .widget<FractionallySizedBox>(
            find.ancestor(
              of: find.byWidgetPredicate(
                (w) => w is ColoredBox && w.color == const Color(0xFF0E7A6D),
              ),
              matching: find.byType(FractionallySizedBox),
            ),
          )
          .widthFactor!;
      double offset() => tester
          .state<ScrollableState>(
            find.descendant(
              of: find.byType(_ScrollingText),
              matching: find.byType(Scrollable),
            ),
          )
          .position
          .pixels;
      Future<void> open(String label, int n) async {
        await tester.tap(find.text(label).at(n));
        await settle(tester);
      }

      Future<void> close() async {
        await tester.tap(find.text('Close'));
        await settle(tester);
      }

      Future<void> swipe() async {
        await tester.drag(find.byType(_ScrollingText), const Offset(0, -300));
        await tester.pumpAndSettle();
      }

      void expectFreshOpen(String what) {
        expect(offset(), 0, reason: '$what: at the top');
        expect(bar(), 0, reason: '$what: progress starts at 0');
        expect(
          find.text('Scroll to the end to accept'),
          findsOneWidget,
          reason: '$what: Accept is locked',
        );
        expect(find.text('Accept'), findsNothing, reason: what);
      }

      // Part of the way down, then closed.
      await open('Read', 0);
      expectFreshOpen('first open');
      await swipe();
      expect(offset(), greaterThan(0));
      expect(bar(), inExclusiveRange(0, 1));
      await close();
      // The card follows the box: a partial read leaves it on Read, with no
      // "Read again" and no read mark, as on every platform.
      expect(find.text('Read again'), findsNothing);
      expect(find.text('Read'), findsNWidgets(2));

      // The same document again: from the top.
      await open('Read', 0);
      expectFreshOpen('same document, after a partial read');

      // To the end, then closed without accepting.
      for (var i = 0; i < 60 && find.text('Accept').evaluate().isEmpty; i++) {
        await swipe();
      }
      expect(find.text('Accept'), findsOneWidget);
      expect(bar(), 1);
      await close();

      // The same document once more, now through "Read again": the end
      // reached before does not carry over.
      expect(find.text('Read again'), findsOneWidget);
      await open('Read again', 0);
      expectFreshOpen('same document, after reaching the end');
      await close();

      // Another document after one was read to the end. The first card now
      // has "Read again" and its "Read" mark; the second still has Read.
      await open('Read', find.text('Read').evaluate().length - 1);
      expect(find.text('Title of privacy'), findsWidgets);
      expectFreshOpen('another document');
    });

    testWidgets('a new gate session starts with no scroll evidence', (
      tester,
    ) async {
      for (var i = 0; i < 2; i++) {
        server.checks.add(
          gate(
            'consent_required',
            pending: [doc('terms')],
            extra: {'require_scroll_to_end': true},
          ),
        );
      }
      // Gate A: read to the end and closed.
      await pumpGate(tester);
      await openTerms(tester);
      await tester.tap(find.text('reach end'));
      await tester.pump();
      await tester.tap(find.text('Close'));
      await settle(tester);
      expect(find.text('Open and read the text to accept it.'), findsNothing);
      expect(find.text('Read again'), findsOneWidget);

      // Gate A goes away; gate B for the same documents starts over.
      await tester.pumpWidget(const SizedBox());
      await pumpGate(tester);
      await settle(tester);
      expect(find.text('Read again'), findsNothing);
      expect(find.text('Open and read the text to accept it.'), findsOneWidget);
      await tester.tap(find.text('I have read and accept this.'));
      await tester.pump();
      expect(tester.widget<CheckBox>(find.byType(CheckBox)).checked, isFalse);
    });

    testWidgets('the progress bar follows the page', (tester) async {
      late ValueChanged<double> progress;
      readerViewBuilder = (context, html, onEnd, onProgress) {
        progress = onProgress;
        return const SizedBox();
      };
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(tester, requireScrollToEnd: true);
      await openTerms(tester);
      double bar() => tester
          .widget<FractionallySizedBox>(
            find.ancestor(
              of: find.byWidgetPredicate(
                (w) => w is ColoredBox && w.color == const Color(0xFF0E7A6D),
              ),
              matching: find.byType(FractionallySizedBox),
            ),
          )
          .widthFactor!;
      expect(bar(), 0);
      progress(0.4);
      await tester.pump();
      expect(bar(), 0.4);
    });
  });

  testWidgets('a failed save shows the banner and Continue retries', (
    tester,
  ) async {
    server.checks.add(gate('consent_required', pending: [doc('terms')]));
    server.records
      ..add(http.Response('', 503))
      ..add(http.Response('', 503))
      ..add(receipt(gate: gate('allow')));
    await pumpGate(tester);
    await settle(tester);
    await tester.tap(find.text('Read'));
    await settle(tester);
    await tester.tap(find.text('Accept'));
    await settle(tester);
    await tester.tap(find.text('Continue'));
    await settle(tester);
    expect(
      find.text('Your answers were not saved. Try again.'),
      findsOneWidget,
    );
    expect(find.text('1 of 1 required accepted'), findsNothing);
    await tester.tap(find.text('Continue'));
    await settle(tester);
    expect(find.text('protected'), findsOneWidget);
    expect(
      server.recorded.map((b) => b['idempotency_key']).toSet(),
      hasLength(1),
    );
  });

  testWidgets('the empty form offers Continue', (tester) async {
    server.checks.add(gate('allow', optional: [doc('news', required: false)]));
    await tester.pumpWidget(
      MaterialApp(
        home: ConsentGate(
          client: server.client(),
          gate: 'signup',
          offerOptional: true,
          child: const Text('protected'),
        ),
      ),
    );
    await settle(tester);
    expect(find.text('Optional'.toUpperCase()), findsOneWidget);
    expect(find.text('Continue'), findsOneWidget, reason: 'nothing required');
  });

  group('look', () {
    BoxDecoration deco(WidgetTester tester, String text) =>
        tester
                .widget<DecoratedBox>(
                  find
                      .ancestor(
                        of: find.text(text),
                        matching: find.byType(DecoratedBox),
                      )
                      .first,
                )
                .decoration
            as BoxDecoration;

    testWidgets('a disabled Continue is neutral grey with a 1 px outline', (
      tester,
    ) async {
      for (final accent in [null, const Color(0xFF2563EB)]) {
        for (final dark in [false, true]) {
          server.checks.add(gate('consent_required', pending: [doc('terms')]));
          await pumpGate(
            tester,
            appTheme: dark ? ThemeData.dark() : ThemeData.light(),
            theme: accent == null ? null : OpenConsentryTheme.accent(accent),
          );
          await settle(tester);
          final t = resolveTheme(
            null,
            null,
            dark ? Brightness.dark : Brightness.light,
            warn: false,
          );
          final d = deco(tester, 'Continue');
          expect(d.color, t.disabledFill);
          expect((d.border! as Border).top.color, t.border);
          expect((d.border! as Border).top.width, 1);
          expect(
            tester.widget<Text>(find.text('Continue')).style!.color,
            t.secondaryText,
          );
        }
      }
    });

    testWidgets('every control is at least 48 high', (tester) async {
      server.checks.add(
        gate(
          'consent_required',
          pending: [doc('terms')],
          optional: [doc('news', required: false)],
        ),
      );
      await pumpGate(tester);
      await settle(tester);
      for (final p in tester.widgetList<Pressable>(find.byType(Pressable))) {
        final size = tester.getSize(find.byWidget(p));
        expect(size.height, greaterThanOrEqualTo(48));
      }
    });

    testWidgets('code accent wins over the server; the server over defaults', (
      tester,
    ) async {
      server.checks
        ..add(
          gate(
            'consent_required',
            pending: [doc('terms')],
            extra: {
              'theme': {
                'light': {'accent': '#7C3AED', 'surface': '#FAFAF7'},
                'corner_radius': 14,
              },
            },
          ),
        )
        ..add(
          gate(
            'consent_required',
            pending: [doc('terms')],
            extra: {
              'theme': {
                'light': {'accent': '#7C3AED'},
              },
            },
          ),
        );
      await pumpGate(tester);
      await settle(tester);
      await tester.tap(find.text('Read'));
      await settle(tester);
      await tester.tap(find.text('Accept'));
      await settle(tester);
      Container box() => tester.widget<Container>(
        find
            .descendant(
              of: find.byType(CheckBox),
              matching: find.byType(Container),
            )
            .first,
      );
      var d = box().decoration! as BoxDecoration;
      expect(d.color, const Color(0xFF7C3AED), reason: 'server accent');
      expect(d.borderRadius, BorderRadius.circular(6), reason: 'r 14 → 6');
      final card = deco(tester, 'Title of terms');
      expect(card.color, const Color(0xFFFAFAF7));
      expect(card.borderRadius, BorderRadius.circular(14));

      await pumpGate(
        tester,
        theme: OpenConsentryTheme.accent(const Color(0xFF2563EB)),
      );
      await settle(tester);
      await tester.tap(find.text('Read'));
      await settle(tester);
      await tester.tap(find.text('Accept'));
      await settle(tester);
      d = box().decoration! as BoxDecoration;
      expect(d.color, const Color(0xFF2563EB), reason: 'code accent');
    });

    testWidgets('the ThemeExtension on the app theme is used', (tester) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(
        tester,
        appTheme: ThemeData(
          extensions: [OpenConsentryTheme.accent(const Color(0xFF2563EB))],
        ),
      );
      await settle(tester);
      await tester.tap(find.text('Read'));
      await settle(tester);
      final d = deco(tester, 'Accept');
      expect(d.color, const Color(0xFF2563EB));
    });

    testWidgets('wide screens get a 560 modal on the scrim', (tester) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(tester, size: const Size(1024, 768));
      await settle(tester);
      final panel = find.byType(ModalPanel);
      expect(panel, findsOneWidget);
      final card = tester.getSize(
        find
            .ancestor(
              of: find.text('Before you continue'),
              matching: find.byType(ClipRRect),
            )
            .first,
      );
      expect(card.width, 560);
      await tester.tap(find.text('Read'));
      await settle(tester);
      final reader = tester.getSize(
        find
            .ancestor(of: find.text('Close'), matching: find.byType(ClipRRect))
            .first,
      );
      expect(reader.width, 760);
    });

    testWidgets('phones get the full screen', (tester) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(tester, size: const Size(390, 844));
      await settle(tester);
      expect(find.byType(ModalPanel), findsNothing);
    });

    testWidgets('a failing custom theme warns in debug builds', (tester) async {
      final seen = <String>[];
      ThemeWarnings.sink = seen.add;
      addTearDown(() => ThemeWarnings.sink = null);
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(
        tester,
        theme: const OpenConsentryTheme(
          light: OpenConsentryColors(
            accent: Color(0xFFF59E0B),
            accentForeground: Color(0xFFFFFFFF),
          ),
        ),
      );
      await settle(tester);
      expect(seen.toSet(), {
        '[OpenConsentry] theme: accent_foreground on accent 2.15:1 < 4.5:1',
      });
    });
  });

  group('when the client or gate changes', () {
    /// A client whose checks come from [answer], counting the gates asked.
    ConsentClient clientFor(
      Future<http.Response> Function(String gate) answer,
      List<String> asked,
    ) => ConsentClient(
      baseUrl: 'https://consent.example.com',
      token: 'oc_ct_test',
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

  group('layout and wording', () {
    Rect rectOf(WidgetTester tester, Finder f) => tester.getRect(f);

    Future<void> readFirst(WidgetTester tester) async {
      await tester.tap(find.text('Read'));
      await settle(tester);
      await tester.tap(find.text('Accept'));
      await settle(tester);
    }

    for (final size in const [Size(390, 844), Size(1024, 1366)]) {
      testWidgets('the ✓ Read mark ends at the card edge (${size.width})', (
        tester,
      ) async {
        server.checks.add(gate('consent_required', pending: [doc('terms')]));
        await pumpGate(tester, size: size);
        await settle(tester);
        await readFirst(tester);
        final card = rectOf(tester, find.byType(DocumentCard));
        final mark = rectOf(
          tester,
          find
              .ancestor(of: find.text('Read'), matching: find.byType(Row))
              .first,
        );
        // 16 padding inside the 1 px border.
        expect(mark.right, closeTo(card.right - 17, 0.5));
      });
    }

    testWidgets('while saving, Continue keeps the accent and its label', (
      tester,
    ) async {
      final answer = Completer<http.Response>();
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      server.records.add(answer.future);
      await pumpGate(tester);
      await settle(tester);
      await readFirst(tester);
      await tester.tap(find.text('Continue'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));

      final t = resolveTheme(null, null, Brightness.light, warn: false);
      final deco =
          tester
                  .widget<DecoratedBox>(
                    find
                        .ancestor(
                          of: find.text('Saving…'),
                          matching: find.byType(DecoratedBox),
                        )
                        .first,
                  )
                  .decoration
              as BoxDecoration;
      expect(deco.color, t.accent);
      expect(
        tester.widget<Text>(find.text('Saving…')).style!.color,
        t.accentForeground,
      );
      expect(find.byType(Spinner), findsOneWidget);
      await tester.tap(find.text('Saving…'));
      await tester.pump();
      expect(server.recorded, hasLength(1), reason: 'input is blocked');

      answer.complete(http.Response(js(receipt(gate: gate('allow'))), 200));
      await settle(tester);
      expect(find.text('protected'), findsOneWidget);
    });

    testWidgets('on wide screens the reader puts Accept on the right', (
      tester,
    ) async {
      server.checks.add(gate('consent_required', pending: [doc('terms')]));
      await pumpGate(tester, size: const Size(1024, 1366));
      await settle(tester);
      await tester.tap(find.text('Read'));
      await settle(tester);
      final panel = rectOf(
        tester,
        find
            .ancestor(of: find.text('Close'), matching: find.byType(ClipRRect))
            .first,
      );
      final button = rectOf(
        tester,
        find
            .ancestor(of: find.text('Accept'), matching: find.byType(Pressable))
            .first,
      );
      expect(button.width, lessThan(panel.width / 2));
      expect(button.width, greaterThanOrEqualTo(220));
      expect(button.right, closeTo(panel.right - 28, 0.5));
    });

    test('the progress line counts, also when all are accepted', () {
      expect(ConsentLabels.en.progressLine(1, 2), '1 of 2 required accepted');
      expect(ConsentLabels.en.progressLine(2, 2), '2 of 2 required accepted');
      expect(
        ConsentLabels.tr.progressLine(2, 2),
        '2 zorunlu metinden 2 tanesi kabul edildi',
      );
    });

    test('Turkish evidence wording says kabul', () {
      expect(
        ConsentLabels.tr.intro,
        'Lütfen aşağıdaki metinleri okuyup kabul edin.',
      );
      expect(
        ConsentLabels.tr.versionLine(4, 3),
        'SÜRÜM 4 · V3 KABUL EDİLMİŞTİ',
      );
      for (final s in [
        ConsentLabels.tr.intro,
        ConsentLabels.tr.scrollToEnd,
        ConsentLabels.tr.acceptedVersion,
        ConsentLabels.tr.emptyTitle,
        ConsentLabels.tr.emptyMessage,
      ]) {
        expect(s.toLowerCase(), isNot(contains('onay')));
      }
    });
  });
}

/// A stand-in for the reader's web view that scrolls like one: it reports the
/// progress while it scrolls and the end once its bottom is on screen.
class _ScrollingText extends StatefulWidget {
  const _ScrollingText({required this.onEnd, required this.onProgress});

  final VoidCallback onEnd;
  final ValueChanged<double> onProgress;

  @override
  State<_ScrollingText> createState() => _ScrollingTextState();
}

class _ScrollingTextState extends State<_ScrollingText> {
  bool _sent = false;

  bool _onScroll(ScrollMetrics m) {
    final max = m.maxScrollExtent;
    final p = max <= 0 ? 1.0 : (m.pixels / max).clamp(0.0, 1.0);
    if (p >= 1 && !_sent) {
      _sent = true;
      widget.onEnd();
    }
    widget.onProgress(p);
    return false;
  }

  @override
  Widget build(BuildContext context) =>
      NotificationListener<ScrollUpdateNotification>(
        onNotification: (n) => _onScroll(n.metrics),
        child: ListView(
          children: [
            for (var i = 1; i <= 40; i++)
              SizedBox(height: 80, child: Text('Section $i')),
          ],
        ),
      );
}
