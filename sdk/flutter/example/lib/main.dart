import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:http/http.dart' as http;
import 'package:openconsentry_flutter/openconsentry_flutter.dart';

// Your backend issues a client token for the signed-in user. Never put a
// secret key in an app.
final client = ConsentClient.withTokenProvider(
  baseUrl: 'https://consent.example.com',
  tokenProvider: () async {
    final res = await http.post(
      Uri.parse('https://api.example.com/consent-token'),
      headers: {'Authorization': 'Bearer your-login-session'},
    );
    if (res.statusCode != 200) {
      throw StateError('consent token: HTTP ${res.statusCode}');
    }
    return (jsonDecode(res.body) as Map<String, dynamic>)['token'] as String;
  },
);

// Optional: the consent UI's look. Unset values come from the workspace's
// appearance in the panel, then from the defaults.
const consentTheme = OpenConsentryTheme(
  light: OpenConsentryColors(accent: Color(0xFF2563EB)),
  dark: OpenConsentryColors(accent: Color(0xFF608FF5)),
);

void main() => runApp(const ExampleApp());

class ExampleApp extends StatelessWidget {
  const ExampleApp({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(
    theme: ThemeData(extensions: const [consentTheme]),
    darkTheme: ThemeData(
      brightness: Brightness.dark,
      extensions: const [consentTheme],
    ),
    home: Scaffold(
      body: ConsentGate(
        client: client,
        gate: 'signup',
        language: 'en',
        labels: ConsentLabels.en,
        metadata: const {'screen': 'signup'},
        onAllow: (res, receipt) => debugPrint('allowed: ${res.gate}'),
        onError: (error) => debugPrint('consent error: $error'),
        child: const Center(child: Text('Sign-up form')),
      ),
    ),
  );
}
