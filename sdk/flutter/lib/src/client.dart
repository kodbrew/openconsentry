import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import 'models.dart';

/// Every error of [ConsentClient]: an error answer from the server, for
/// example 409 `version_mismatch`, or a failure before there was one.
///
/// [status] is 0 when no answer came: [code] is then `network` (the request
/// did not get through), `timeout` (no answer in time), `bad_response` (an
/// answer that is not what the API sends, or larger than 16 MiB) or
/// `invalid_token` (a token that is not a client token), `bad_request` (a
/// request that cannot be sent as JSON, for example metadata with a
/// `DateTime`) or `token_provider` (your token provider threw; see [cause]).
/// A 3xx answer is `redirect`, as redirects are never followed. Treat every
/// error as "not allowed" (fail closed).
final class ConsentError implements Exception {
  const ConsentError(
    this.status,
    this.code,
    this.message, [
    this.details,
    this.cause,
  ]);

  /// The HTTP status, or 0 when no answer came.
  final int status;

  /// The server's error code, `http_error` when its body had none, or one of
  /// the SDK's codes above.
  final String code;
  final String message;
  final Map<String, dynamic>? details;

  /// The error behind this one: for `token_provider`, what your token
  /// provider threw; for `network`, the HTTP client's error.
  final Object? cause;

  @override
  String toString() => 'ConsentError($status $code): $message';
}

/// The documents need explicit consent and cannot be accepted with a
/// purchase button ([documents] are their keys). [ConsentClient.recordClickwrap]
/// throws it before sending anything when the gate also has pending
/// documents that need explicit consent, and every call throws it for the
/// server's 422 `consent_requires_explicit`. Ask for those with
/// `ConsentGate`, then check the gate again.
final class ConsentRequiresExplicitError extends ConsentError {
  ConsentRequiresExplicitError(List<String> documents, [String? message])
    : documents = List.unmodifiable(documents),
      super(
        422,
        'consent_requires_explicit',
        message ??
            '${documents.join(', ')} need explicit consent and cannot be '
                'accepted with a purchase button',
        {'documents': documents},
      );

  /// Keys of the documents that need explicit consent.
  final List<String> documents;
}

/// Client for apps. It uses a short-lived client token your server issues
/// with the secret key (`POST /v1/client-tokens`); it can act for that one
/// customer only.
///
/// Every call fails closed: on any error it throws a [ConsentError], and
/// [isAllowed] is false for anything but an explicit `allow`.
///
/// The base URL must use `https`. Plain `http` throws a [ConsentError] with
/// code `invalid_base_url` unless the host is `localhost`, `127.0.0.1` or
/// `::1`, or `allowInsecureHttp` is true. Redirects are never followed.
///
/// Create one client and keep it (for example in a top-level variable or
/// your dependency injection), not one per `build`.
final class ConsentClient {
  /// A client with a fixed client token.
  ///
  /// [baseUrl] is for example `https://consent.example.com`. [timeout] is per
  /// attempt (default 5 s); a call whose attempt fails on the network, times
  /// out or gets 502/503/504 is tried once more.
  ConsentClient({
    required String baseUrl,
    required String token,
    Duration timeout = const Duration(seconds: 5),
    http.Client? httpClient,
    bool allowInsecureHttp = false,
  }) : this._(
         baseUrl,
         token,
         null,
         timeout,
         Duration.zero,
         httpClient,
         allowInsecureHttp,
       );

  /// A client that fetches a fresh client token from your server. Calls made
  /// while a fetch is under way share it. When the server answers 401, the
  /// token is replaced once and the call tried once more.
  ///
  /// [tokenTimeout] (default 5 s) limits each call of [tokenProvider], apart
  /// from the request's own [timeout]; when it runs out the call fails with
  /// code `timeout`. An error thrown by [tokenProvider] becomes a
  /// [ConsentError] with code `token_provider` and the error as its
  /// [ConsentError.cause], except a network error (`http.ClientException`),
  /// which is code `network` and is tried once more like the request itself.
  ConsentClient.withTokenProvider({
    required String baseUrl,
    required Future<String> Function() tokenProvider,
    Duration timeout = const Duration(seconds: 5),
    Duration tokenTimeout = const Duration(seconds: 5),
    http.Client? httpClient,
    bool allowInsecureHttp = false,
  }) : this._(
         baseUrl,
         null,
         tokenProvider,
         timeout,
         tokenTimeout,
         httpClient,
         allowInsecureHttp,
       );

  ConsentClient._(
    String baseUrl,
    String? token,
    this._provider,
    this._timeout,
    this._tokenTimeout,
    http.Client? httpClient,
    bool allowInsecureHttp,
  ) : _base = _checkBaseUrl(baseUrl, allowInsecureHttp),
      _fixed = token,
      _ownsHttp = httpClient == null,
      _http = httpClient ?? http.Client();

  final String _base;
  final String? _fixed;
  final Future<String> Function()? _provider;
  final Duration _timeout;
  final Duration _tokenTimeout;
  final http.Client _http;
  final bool _ownsHttp;
  String? _cached;
  Future<String>? _pending;
  final _opened = <String>{};

  /// Keys of the documents opened in the SDK's reader (`openDocument`) during
  /// this session, in the order first opened. [recordClickwrap] sends those
  /// it accepts as `opened_documents`.
  Set<String> get openedDocuments => Set.unmodifiable(_opened);

  /// Notes that the person opened [key] in a reader. `openDocument` calls it
  /// once the reader is on screen; call it yourself only from your own
  /// reader.
  void markDocumentOpened(String key) => _opened.add(key);

  /// Forgets the opened documents, for example when another person signs in
  /// on the same client.
  void resetOpenedDocuments() => _opened.clear();

  /// Closes the HTTP client this client made. An `httpClient` you passed in
  /// is yours to close.
  void close() {
    if (_ownsHttp) _http.close();
  }

  /// Checks a gate for the token's customer. [language] picks the text's
  /// language (default: the workspace's).
  Future<GateResult> checkGate(String gate, {String? language}) => _call(
    'POST',
    '/v1/client/gates/${Uri.encodeComponent(gate)}/check',
    {'language': language ?? ''},
    GateResult.fromJson,
  );

  /// Records decisions. Without an idempotency key a random one is used, so
  /// the retry never records twice. [presentation] says how they were asked
  /// for (the gate sends an explicit one); null sends none.
  Future<Receipt> record({
    String? gate,
    String? language,
    required List<DecisionInput> decisions,
    String? idempotencyKey,
    Map<String, Object?>? metadata,
    Presentation? presentation,
  }) => _call(
    'POST',
    '/v1/client/consents',
    recordBody(
      gate: gate,
      language: language,
      decisions: decisions,
      metadata: metadata,
      presentation: presentation,
    )..['idempotency_key'] = idempotencyKey ?? newIdempotencyKey(),
    Receipt.fromJson,
  );

  /// Records acceptance of the gate's pending contracts and notices by a tap
  /// on a purchase button ("clickwrap"). Call it when the person taps the
  /// button, with the gate result whose documents were linked next to it.
  ///
  /// It sends the keys of those the person opened with `openDocument`
  /// ([openedDocuments]) as `opened_documents`. With nothing to accept it
  /// sends nothing and returns an empty receipt.
  ///
  /// [actionLabel] is the button's text, for example `Buy` (at most 80
  /// characters). [surface] is where the button is, for example `paywall` (at
  /// most 40 characters of a-z, 0-9, `_` and `-`). [language] defaults to the
  /// gate check's.
  ///
  /// Throws [ConsentRequiresExplicitError] when the gate also has pending
  /// documents that need explicit consent. Nothing is sent then; show those
  /// with `ConsentGate` first.
  Future<Receipt> recordClickwrap(
    GateResult gate, {
    required String actionLabel,
    required String surface,
    String? language,
    String? idempotencyKey,
    Map<String, Object?>? metadata,
  }) async {
    final explicit = explicitDocuments(gate);
    if (explicit.isNotEmpty) {
      throw ConsentRequiresExplicitError([
        for (final d in explicit) d.document,
      ]);
    }
    final docs = clickwrapDocuments(gate);
    if (docs.isEmpty) return const Receipt(events: [], replayed: false);
    return record(
      gate: gate.gate.isEmpty ? null : gate.gate,
      language: language ?? (gate.language.isEmpty ? null : gate.language),
      decisions: [
        for (final d in docs)
          DecisionInput(
            document: d.document,
            versionId: d.versionId,
            sha256: d.sha256,
            action: DecisionAction.accept,
          ),
      ],
      idempotencyKey: idempotencyKey,
      metadata: metadata,
      presentation: Presentation(
        method: PresentationMethod.clickwrap,
        actionLabel: actionLabel,
        surface: surface,
        // The server accepts only keys among the recorded documents.
        openedDocuments: [
          for (final d in docs)
            if (_opened.contains(d.document)) d.document,
        ],
      ),
    );
  }

  /// One document of the workspace with its text, as the person would read
  /// it, and the versions in effect (`GET /v1/client/documents/{key}`).
  ///
  /// [key] is the document's key, for example `terms`. Without [version], the
  /// current one; a version not in effect answers 404 `not_found`. [language]
  /// picks the text's language (default: the workspace's).
  Future<ConsentDocument> getDocument(
    String key, {
    int? version,
    String? language,
  }) {
    final query = [
      if (version != null) 'version=$version',
      if (language != null && language.isNotEmpty)
        'language=${Uri.encodeComponent(language)}',
    ].join('&');
    return _call(
      'GET',
      '/v1/client/documents/${Uri.encodeComponent(key)}'
          '${query.isEmpty ? '' : '?$query'}',
      null,
      ConsentDocument.fromJson,
    );
  }

  /// The document's public web page, or null when its public link is off or
  /// the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
  Future<String?> documentUrl(String key) async =>
      (await getDocument(key)).publicUrl;

  /// Withdraws the customer's acceptance of the version they last accepted.
  Future<Receipt> withdraw({
    required String document,
    String? idempotencyKey,
    Map<String, Object?>? metadata,
  }) => _call('POST', '/v1/client/consents/withdraw', {
    'document': document,
    'idempotency_key': idempotencyKey ?? newIdempotencyKey(),
    'metadata': ?metadata,
  }, Receipt.fromJson);

  /// Which version of each document the token's customer accepted
  /// (`GET /v1/client/status`), as decoded JSON.
  Future<Map<String, dynamic>> status() =>
      _call('GET', '/v1/client/status', null, (json) => json);

  /// Sends a request and decodes its JSON object with [decode]. An answer of
  /// another shape is a `bad_response` error, never a raw [TypeError].
  Future<T> _call<T>(
    String method,
    String path,
    Object? body,
    T Function(Map<String, dynamic> json) decode,
  ) async {
    final data = await _request(method, path, body);
    try {
      if (data is Map<String, dynamic>) return decode(data);
    } on TypeError catch (e) {
      throw ConsentError(0, 'bad_response', 'OpenConsentry: $e');
    }
    throw const ConsentError(
      0,
      'bad_response',
      'OpenConsentry: expected a JSON object',
    );
  }

  /// At most two attempts: the second after a dropped connection, a timeout
  /// or an unavailable server, or with a fresh token after a 401. Writes
  /// carry an idempotency key, so a second attempt never records twice.
  Future<Object?> _request(String method, String path, Object? body) async {
    final encoded = body == null ? null : encodeBody(body);
    String? rejected;
    for (var attempt = 1; ; attempt++) {
      try {
        final token = await _token(rejected);
        final res = await _send(method, path, encoded, token);
        if (res.statusCode == 401 && _provider != null && attempt == 1) {
          rejected = token;
          continue;
        }
        return _decode(res);
      } on ConsentError catch (e) {
        if (attempt > 1 || !_retryable(e)) rethrow;
      }
    }
  }

  /// One HTTP exchange within the timeout. On timeout the request is
  /// aborted.
  Future<http.Response> _send(
    String method,
    String path,
    String? body,
    String token,
  ) async {
    final abort = Completer<void>();
    final req =
        http.AbortableRequest(
            method,
            Uri.parse(_base + path),
            abortTrigger: abort.future,
          )
          // A redirect would carry the token to another URL; a 3xx is
          // returned as an error instead.
          ..followRedirects = false
          ..headers['Authorization'] = 'Bearer $token'
          ..headers['User-Agent'] = 'openconsentry-flutter/$sdkVersion';
    if (body != null) {
      req.headers['Content-Type'] = 'application/json';
      req.body = body;
    }
    try {
      return await () async {
        return _readLimited(await _http.send(req));
      }().timeout(
        _timeout,
        onTimeout: () {
          abort.complete();
          throw ConsentError(
            0,
            'timeout',
            'OpenConsentry: no answer within ${_timeout.inMilliseconds} ms',
          );
        },
      );
    } on ConsentError {
      rethrow;
    } on Exception catch (e) {
      throw ConsentError(0, 'network', 'OpenConsentry: $e', null, e);
    }
  }

  /// The token to send: the fixed one, else the cached one unless the server
  /// [rejected] it, else a fresh one. Concurrent callers share one fetch.
  Future<String> _token(String? rejected) async {
    final fixed = _fixed;
    if (fixed != null) return _checkToken(fixed);
    final cached = _cached;
    if (cached != null && cached != rejected) return cached;
    return _pending ??= _fetchToken().whenComplete(() => _pending = null);
  }

  Future<String> _fetchToken() async {
    final String token;
    try {
      token = await _provider!().timeout(_tokenTimeout);
    } on TimeoutException {
      throw ConsentError(
        0,
        'timeout',
        'OpenConsentry: the token provider gave no token within '
            '${_tokenTimeout.inMilliseconds} ms',
      );
    } on http.ClientException catch (e) {
      throw ConsentError(
        0,
        'network',
        'OpenConsentry: token provider: $e',
        null,
        e,
      );
    } on ConsentError {
      rethrow;
    } catch (e, stack) {
      Error.throwWithStackTrace(
        ConsentError(
          0,
          'token_provider',
          'OpenConsentry: the token provider failed: $e',
          null,
          e,
        ),
        stack,
      );
    }
    return _cached = _checkToken(token);
  }
}

/// Refuses anything but a client token, so a secret key put in an app by
/// mistake fails at once. The message never repeats the token.
String _checkToken(String token) {
  if (token.startsWith('oc_ct_')) return token;
  throw const ConsentError(
    0,
    'invalid_token',
    'OpenConsentry: the token is not a client token (oc_ct_...). Get one '
        'from your backend; never put a secret key (oc_live_..., oc_test_...) '
        'in an app.',
  );
}

/// [body] as JSON. A value JSON cannot hold, for example a `DateTime` in
/// the metadata, is a `bad_request` error and nothing is sent.
String encodeBody(Object body) {
  try {
    return jsonEncode(body);
  } on JsonUnsupportedObjectError catch (e) {
    throw ConsentError(
      0,
      'bad_request',
      'OpenConsentry: the request cannot be sent as JSON: a '
          '${e.unsupportedObject.runtimeType} is not a JSON value',
    );
  }
}

/// The version sent in the User-Agent; a test keeps it equal to pubspec's.
const sdkVersion = '0.1.0';

/// The body of a recording without its idempotency key, as [ConsentClient.record]
/// sends it. The gate compares it to decide whether a retry may reuse a key.
Map<String, Object?> recordBody({
  String? gate,
  String? language,
  required List<DecisionInput> decisions,
  Map<String, Object?>? metadata,
  Presentation? presentation,
}) => {
  'gate': ?gate,
  'language': ?language,
  'decisions': [for (final d in decisions) d.toJson()],
  'metadata': ?metadata,
  'presentation': ?presentation?.toJson(),
};

/// The answer's JSON, or the error it stands for.
Object? _decode(http.Response res) {
  final status = res.statusCode;
  if (status >= 300 && status < 400) {
    throw ConsentError(
      status,
      'redirect',
      'OpenConsentry: the server answered with a redirect, which is never '
          'followed (check the base URL)',
    );
  }
  if (status < 200 || status >= 300) throw _errorOf(res);
  try {
    return jsonDecode(utf8.decode(res.bodyBytes));
  } on FormatException {
    throw ConsentError(
      0,
      'bad_response',
      'OpenConsentry: the answer to a $status is not JSON',
    );
  }
}

ConsentError _errorOf(http.Response res) {
  Map<String, dynamic>? e;
  try {
    final data = jsonDecode(utf8.decode(res.bodyBytes));
    if (data is Map<String, dynamic> && data['error'] is Map<String, dynamic>) {
      e = data['error'] as Map<String, dynamic>;
    }
  } on FormatException {
    // not JSON
  }
  final code = e?['code'];
  final message = e?['message'];
  final details = e?['details'];
  final text = message is String
      ? message
      : (res.reasonPhrase ?? 'HTTP ${res.statusCode}');
  if (res.statusCode == 422 && code == 'consent_requires_explicit') {
    final docs = details is Map ? details['documents'] : null;
    return ConsentRequiresExplicitError([
      if (docs is List)
        for (final d in docs)
          if (d is String) d,
    ], text);
  }
  return ConsentError(
    res.statusCode,
    code is String ? code : 'http_error',
    text,
    details is Map<String, dynamic> ? details : null,
  );
}

/// The largest response body read, like the Kotlin client.
const _maxBodyBytes = 16 << 20;

/// Reads a body of at most [_maxBodyBytes]; a larger one is a
/// `bad_response` error.
Future<http.Response> _readLimited(http.StreamedResponse res) async {
  ConsentError tooLarge() => const ConsentError(
    0,
    'bad_response',
    'OpenConsentry: response larger than $_maxBodyBytes bytes',
  );
  final length = res.contentLength;
  if (length != null && length > _maxBodyBytes) throw tooLarge();
  final bytes = BytesBuilder(copy: false);
  await for (final chunk in res.stream) {
    if (bytes.length + chunk.length > _maxBodyBytes) throw tooLarge();
    bytes.add(chunk);
  }
  return http.Response.bytes(
    bytes.takeBytes(),
    res.statusCode,
    request: res.request,
    headers: res.headers,
    isRedirect: res.isRedirect,
    persistentConnection: res.persistentConnection,
    reasonPhrase: res.reasonPhrase,
  );
}

const _loopbackHosts = {'localhost', '127.0.0.1', '::1', '[::1]'};

/// Accepts https, and plain http only for a loopback host or with the opt-in,
/// so a token never crosses the network in cleartext by mistake. Returns the
/// URL without trailing slashes.
String _checkBaseUrl(String baseUrl, bool allowInsecureHttp) {
  final uri = Uri.tryParse(baseUrl);
  final scheme = uri?.scheme.toLowerCase();
  final host = uri?.host.toLowerCase() ?? '';
  if ((scheme != 'https' && scheme != 'http') || host.isEmpty) {
    throw ConsentError(
      0,
      'invalid_base_url',
      'OpenConsentry: baseUrl must be an http(s) URL with a host, got '
          '$baseUrl',
    );
  }
  if (scheme == 'http' &&
      !allowInsecureHttp &&
      !_loopbackHosts.contains(host)) {
    throw ConsentError(
      0,
      'invalid_base_url',
      'OpenConsentry: baseUrl must use https (got $baseUrl); plain http is '
          'allowed only for localhost, 127.0.0.1 and ::1, or with '
          'allowInsecureHttp: true',
    );
  }
  return baseUrl.replaceFirst(RegExp(r'/+$'), '');
}

/// Worth one more try: 502, 503 and 504, a network error or a timeout. Other
/// answers are final, and so are other errors, for example `token_provider`.
bool _retryable(ConsentError e) =>
    e.status == 502 ||
    e.status == 503 ||
    e.status == 504 ||
    (e.status == 0 && (e.code == 'network' || e.code == 'timeout'));

final _random = Random.secure();

/// A random idempotency key (a version 4 UUID). It only needs to be unique,
/// not secret.
String newIdempotencyKey() {
  final b = List<int>.generate(16, (_) => _random.nextInt(256));
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  final h = [for (final x in b) x.toRadixString(16).padLeft(2, '0')].join();
  return '${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-'
      '${h.substring(16, 20)}-${h.substring(20)}';
}
