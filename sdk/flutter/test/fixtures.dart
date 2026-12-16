import 'dart:convert';

Map<String, dynamic> doc(
  String key, {
  String version = 'v1',
  bool required = true,
  String? category,
}) => {
  'document': key,
  'document_id': 'd-$key',
  'name': key,
  'kind': 'terms',
  'category': ?category,
  'required': required,
  'status': 'outdated',
  'version_id': '$key-$version',
  'version': 2,
  'effective_at': '2026-01-01T00:00:00Z',
  'published_at': '2026-01-01T00:00:00Z',
  'backdated': false,
  'language': 'en',
  'title': 'Title of $key',
  'body_html': '<p>text</p>',
  'sha256': 'sha-$key-$version',
  'accepted_version': 1,
};

Map<String, dynamic> gate(
  String decision, {
  List<Map<String, dynamic>> pending = const [],
  List<Map<String, dynamic>> optional = const [],
  Map<String, dynamic> extra = const {},
}) => {
  'decision': decision,
  'gate': 'signup',
  'customer': 'user-42',
  'mode': 'test',
  'language': 'en',
  'pending': pending,
  'optional_pending': optional,
  'documents': [...pending, ...optional],
  'checked_at': '2026-01-02T00:00:00Z',
  ...extra,
};

Map<String, dynamic> receipt({Map<String, dynamic>? gate}) => {
  'events': [
    {
      'id': 'e1',
      'seq': 7,
      'document': 'terms',
      'version': 2,
      'action': 'accepted',
    },
  ],
  'replayed': false,
  'gate': ?gate,
};

String js(Object o) => jsonEncode(o);
