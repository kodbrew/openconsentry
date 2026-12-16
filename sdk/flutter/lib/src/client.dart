import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import 'models.dart';

/// An error answer from the server, for example 409 `version_mismatch`.
///
/// Network errors and timeouts are thrown as they come (for example
/// `http.ClientException` or [TimeoutException]). Treat every error as "not
/// allowed" (fail closed).
final class ConsentError implements Exception {
  const ConsentError(this.status, this.code, this.message, [this.details]);

  /// The HTTP status.
  final int status;

  /// The server's error code, or `http_error` when the body had none.
  final String code;
  final String message;
  final Map<String, dynamic>? details;

  @override
  String toString() => 'ConsentError($status $code): $message';
}

/// Client for apps. It uses a short-lived client token your server issues
/// with the secret key (`POST /v1/client-tokens`); it can act for that one
/// customer only.
///
/// Every call fails closed: on any error it throws, and [isAllowed] is false
/// for anything but an explicit `allow`.
///
/// The base URL must use `https`. Plain `http` throws an [ArgumentError]
/// unless the host is `localhost`, `127.0.0.1` or `::1`, or
/// `allowInsecureHttp` is true.
final class ConsentClient {
  /// A client with a fixed client token.
  ///
  /// [baseUrl] is for example `https://consent.example.com`. [timeout] is per
  /// attempt (default 5 s); a failed attempt is retried once.
  ConsentClient({
    required String baseUrl,
    required String token,
    Duration timeout = const Duration(seconds: 5),
    http.Client? httpClient,
    bool allowInsecureHttp = false,
  }) : this._(baseUrl, token, null, timeout, httpClient, allowInsecureHttp);

  /// A client that fetches a fresh client token from your server. When the
  /// server answers 401, the token is replaced once and the call retried.
  ConsentClient.withTokenProvider({
    required String baseUrl,
    required Future<String> Function() tokenProvider,
    Duration timeout = const Duration(seconds: 5),
    http.Client? httpClient,
    bool allowInsecureHttp = false,
  }) : this._(
         baseUrl,
         null,
         tokenProvider,
         timeout,
         httpClient,
         allowInsecureHttp,
       );

  ConsentClient._(
    String baseUrl,
    String? token,
    this._provider,
    this._timeout,
    http.Client? httpClient,
    bool allowInsecureHttp,
  ) : _base = _checkBaseUrl(baseUrl, allowInsecureHttp),
      _fixed = token,
      _http = httpClient ?? http.Client();

  final String _base;
  final String? _fixed;
  final Future<String> Function()? _provider;
  final Duration _timeout;
  final http.Client _http;
  String? _cached;

  /// Checks a gate for the token's customer. [language] picks the text's
  /// language (default: the workspace's).
  Future<GateResult> checkGate(String gate, {String? language}) async =>
      GateResult.fromJson(
        await _object(
          'POST',
          '/v1/client/gates/${Uri.encodeComponent(gate)}/check',
          {'language': language ?? ''},
        ),
      );

  /// Records decisions. Without an idempotency key a random one is used, so
  /// the retry never records twice.
  Future<Receipt> record({
    String? gate,
    String? language,
    required List<DecisionInput> decisions,
    String? idempotencyKey,
    Map<String, Object?>? metadata,
  }) async => Receipt.fromJson(
    await _object('POST', '/v1/client/consents', {
      'gate': ?gate,
      'language': ?language,
      'decisions': [for (final d in decisions) d.toJson()],
      'idempotency_key': idempotencyKey ?? _newKey(),
      'metadata': ?metadata,
    }),
  );

  /// Withdraws the customer's acceptance of the version they last accepted.
  Future<Receipt> withdraw({
    required String document,
    String? idempotencyKey,
    Map<String, Object?>? metadata,
  }) async => Receipt.fromJson(
    await _object('POST', '/v1/client/consents/withdraw', {
      'document': document,
      'idempotency_key': idempotencyKey ?? _newKey(),
      'metadata': ?metadata,
    }),
  );

  /// Which version of each document the token's customer accepted
  /// (`GET /v1/client/status`), as decoded JSON.
  Future<Object?> status() => _request('GET', '/v1/client/status', null);

  Future<Map<String, dynamic>> _object(
    String method,
    String path,
    Object? body,
  ) async {
    final data = await _request(method, path, body);
    if (data is! Map<String, dynamic>) {
      throw const FormatException('expected a JSON object');
    }
    return data;
  }

  // One retry for a dropped connection, a timeout or an unavailable server.
  // Writes carry an idempotency key, so a retry never records twice.
  Future<Object?> _request(String method, String path, Object? body) async {
    final encoded = body == null ? null : jsonEncode(body);
    http.Response res;
    try {
      res = await _once(method, path, encoded, false);
    } catch (e) {
      if (!_retryable(e)) rethrow;
      res = await _once(method, path, encoded, false);
    }
    return res.body.isEmpty ? <String, dynamic>{} : jsonDecode(res.body);
  }

  Future<http.Response> _once(
    String method,
    String path,
    String? body,
    bool retried,
  ) async {
    final res = await () async {
      final req = http.Request(method, Uri.parse(_base + path));
      // A redirect would carry the token to another URL; a 3xx is returned
      // as an error instead.
      req.followRedirects = false;
      req.headers['Authorization'] = 'Bearer ${await _token(retried)}';
      if (body != null) {
        req.headers['Content-Type'] = 'application/json';
        req.body = body;
      }
      return _readLimited(await _http.send(req));
    }().timeout(_timeout);
    if (res.statusCode == 401 && !retried && _provider != null) {
      return _once(method, path, body, true);
    }
    if (res.statusCode < 200 || res.statusCode >= 300) {
      final e = _errorBody(res.body);
      throw ConsentError(
        res.statusCode,
        e?['code'] is String ? e!['code'] as String : 'http_error',
        e?['message'] is String
            ? e!['message'] as String
            : (res.reasonPhrase ?? 'HTTP ${res.statusCode}'),
        e?['details'] is Map<String, dynamic>
            ? e!['details'] as Map<String, dynamic>
            : null,
      );
    }
    return res;
  }

  Future<String> _token(bool fresh) async {
    final fixed = _fixed;
    if (fixed != null) return fixed;
    final cached = _cached;
    if (cached != null && !fresh) return cached;
    return _cached = await _provider!();
  }
}

/// The largest response body read, like the Kotlin client.
const _maxBodyBytes = 16 << 20;

/// Reads a body of at most [_maxBodyBytes]; a larger one fails with an
/// [http.ClientException], like other network errors.
Future<http.Response> _readLimited(http.StreamedResponse res) async {
  http.ClientException tooLarge() => http.ClientException(
    'OpenConsentry: response larger than $_maxBodyBytes bytes',
    res.request?.url,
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
    throw ArgumentError.value(
      baseUrl,
      'baseUrl',
      'OpenConsentry: must be an http(s) URL with a host',
    );
  }
  if (scheme == 'http' &&
      !allowInsecureHttp &&
      !_loopbackHosts.contains(host)) {
    throw ArgumentError.value(
      baseUrl,
      'baseUrl',
      'OpenConsentry: must use https; plain http is allowed only for '
          'localhost, 127.0.0.1 and ::1, or with allowInsecureHttp: true',
    );
  }
  return baseUrl.replaceFirst(RegExp(r'/+$'), '');
}

Map<String, dynamic>? _errorBody(String text) {
  try {
    final data = jsonDecode(text);
    if (data is Map<String, dynamic> && data['error'] is Map<String, dynamic>) {
      return data['error'] as Map<String, dynamic>;
    }
  } on FormatException {
    // not JSON
  }
  return null;
}

/// Server errors worth one more try: 502, 503 and 504, a network error or a
/// timeout. Other answers are final.
bool _retryable(Object e) {
  if (e is ConsentError) {
    return e.status == 502 || e.status == 503 || e.status == 504;
  }
  return true; // network error or timeout
}

final _random = Random.secure();

/// A random idempotency key (a version 4 UUID). It only needs to be unique,
/// not secret.
String _newKey() {
  final b = List<int>.generate(16, (_) => _random.nextInt(256));
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  final h = [for (final x in b) x.toRadixString(16).padLeft(2, '0')].join();
  return '${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-'
      '${h.substring(16, 20)}-${h.substring(20)}';
}
