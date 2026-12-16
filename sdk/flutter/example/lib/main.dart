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
    return (jsonDecode(res.body) as Map<String, dynamic>)['token'] as String;
  },
);

void main() => runApp(const ExampleApp());

class ExampleApp extends StatelessWidget {
  const ExampleApp({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(
    home: Scaffold(
      body: SafeArea(
        child: ConsentGate(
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
    ),
  );
}
