import 'dart:io';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';
import 'package:test/test.dart';

final class _ThrowingTokens implements AccessTokenProvider {
  @override
  Future<String?> accessToken() async =>
      throw const SocketException('refresh failed: offline');
}

void main() {
  // Regression (2026-11-27): when the session had expired and the refresh
  // failed (offline / revoked), the exception escaped ApiClient instead of
  // becoming a Failure, so callers awaiting a Result got an unhandled error.
  test(
    'a failed session refresh becomes a NetworkFailure, not an exception',
    () async {
      var hit = false;
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) async {
        hit = true;
        await req.response.close();
      });
      addTearDown(() => server.close(force: true));
      final client = ApiClient(
        baseUrl: Uri.parse('http://127.0.0.1:${server.port}'),
        tokens: _ThrowingTokens(),
      );
      final r = await client.get<Object?>('/v1/me', decode: (j) => j);
      expect(r, isA<Err<Object?>>());
      expect((r as Err<Object?>).failure, isA<NetworkFailure>());
      expect(hit, isFalse, reason: 'no unauthenticated request is sent');
    },
  );
  main401();
}

final class _SkewedTokens implements RefreshableAccessTokenProvider {
  int refreshes = 0;
  @override
  Future<String?> accessToken() async => 'stale';
  @override
  Future<String?> refreshedAccessToken() async {
    refreshes++;
    return 'fresh';
  }
}

Future<(HttpServer, List<String>)> _server({required bool acceptFresh}) async {
  final seen = <String>[];
  final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  server.listen((req) async {
    final auth = req.headers.value('authorization') ?? '';
    seen.add(auth);
    final ok = acceptFresh && auth == 'Bearer fresh';
    req.response
      ..statusCode = ok ? 200 : 401
      ..headers.contentType = ContentType.json
      ..write(ok ? '{"ok":true}' : '{"title":"invalid token"}');
    await req.response.close();
  });
  return (server, seen);
}

void main401() {
  test('a rejected token is refreshed once and the request retried', () async {
    final (server, seen) = await _server(acceptFresh: true);
    addTearDown(() => server.close(force: true));
    final tokens = _SkewedTokens();
    final client = ApiClient(
      baseUrl: Uri.parse('http://127.0.0.1:${server.port}'),
      tokens: tokens,
    );
    final r = await client.get<Object?>('/v1/me', decode: (j) => j);
    expect(r, isA<Success<Object?>>());
    expect(seen, ['Bearer stale', 'Bearer fresh']);
    expect(tokens.refreshes, 1);
  });

  test('a second 401 is returned, never looped', () async {
    final (server, seen) = await _server(acceptFresh: false);
    addTearDown(() => server.close(force: true));
    final tokens = _SkewedTokens();
    final client = ApiClient(
      baseUrl: Uri.parse('http://127.0.0.1:${server.port}'),
      tokens: tokens,
    );
    final r = await client.get<Object?>('/v1/me', decode: (j) => j);
    expect((r as Err<Object?>).failure, isA<UnauthenticatedFailure>());
    expect(seen.length, 2);
    expect(tokens.refreshes, 1);
  });
}
