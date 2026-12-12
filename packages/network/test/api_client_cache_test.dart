import 'dart:convert';
import 'dart:io';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';
import 'package:test/test.dart';

final class _Tokens implements AccessTokenProvider {
  @override
  Future<String?> accessToken() async => 't';
}

void main() {
  late HttpServer server;
  late List<String> seen;
  var counter = 0;

  setUp(() async {
    seen = [];
    counter = 0;
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    server.listen((req) async {
      seen.add('${req.method} ${req.uri}');
      counter++;
      req.response
        ..statusCode = 200
        ..headers.contentType = ContentType.json
        ..write(jsonEncode({'n': counter}));
      await req.response.close();
    });
  });
  tearDown(() => server.close(force: true));

  ApiClient client() => ApiClient(
    baseUrl: Uri.parse('http://127.0.0.1:${server.port}'),
    tokens: _Tokens(),
  );

  int n(Result<JsonMap> r) => (r as Success<JsonMap>).value['n']! as int;
  Decoder<JsonMap> obj() => objectDecoder((j) => j);

  test('a cached read is served from memory until it expires', () async {
    final c = client();
    var now = DateTime(2026, 12, 12, 10);
    c.debugSetClock(() => now);
    const ttl = Duration(minutes: 30);
    expect(
      n(await c.get('/v1/gifts/catalogue', decode: obj(), cacheFor: ttl)),
      1,
    );
    expect(
      n(await c.get('/v1/gifts/catalogue', decode: obj(), cacheFor: ttl)),
      1,
    );
    expect(seen, hasLength(1));
    now = now.add(const Duration(minutes: 31));
    expect(
      n(await c.get('/v1/gifts/catalogue', decode: obj(), cacheFor: ttl)),
      2,
    );
    expect(seen, hasLength(2));
  });

  test('reads without cacheFor always go to the network', () async {
    final c = client();
    await c.get('/v1/wallet', decode: obj());
    await c.get('/v1/wallet', decode: obj());
    expect(seen, hasLength(2));
    expect(c.cachedCount, 0);
  });

  test('the query is part of the key', () async {
    final c = client();
    const ttl = Duration(hours: 1);
    await c.get(
      '/v1/locations/cities',
      decode: obj(),
      cacheFor: ttl,
      query: {'query': 'che'},
    );
    await c.get(
      '/v1/locations/cities',
      decode: obj(),
      cacheFor: ttl,
      query: {'query': 'mum'},
    );
    await c.get(
      '/v1/locations/cities',
      decode: obj(),
      cacheFor: ttl,
      query: {'query': 'che'},
    );
    expect(seen, hasLength(2));
  });

  test('a write in the same area drops its cached reads only', () async {
    final c = client();
    const ttl = Duration(hours: 1);
    await c.get('/v1/purchases/packages', decode: obj(), cacheFor: ttl);
    await c.get('/v1/gifts/catalogue', decode: obj(), cacheFor: ttl);
    await c.post('/v1/purchases/orders', decode: obj(), body: {});
    await c.get('/v1/purchases/packages', decode: obj(), cacheFor: ttl);
    await c.get('/v1/gifts/catalogue', decode: obj(), cacheFor: ttl);
    expect(seen.where((s) => s.contains('packages')), hasLength(2));
    expect(seen.where((s) => s.contains('catalogue')), hasLength(1));
  });

  test('clearCache drops everything (sign-out)', () async {
    final c = client();
    const ttl = Duration(hours: 1);
    await c.get('/v1/reels/config', decode: obj(), cacheFor: ttl);
    c.clearCache();
    await c.get('/v1/reels/config', decode: obj(), cacheFor: ttl);
    expect(seen, hasLength(2));
  });

  test('failures are never cached', () async {
    final c = client();
    await server.close(force: true);
    final r = await c.get(
      '/v1/reels/config',
      decode: obj(),
      cacheFor: const Duration(hours: 1),
    );
    expect(r.isSuccess, isFalse);
    expect(c.cachedCount, 0);
  });
}
