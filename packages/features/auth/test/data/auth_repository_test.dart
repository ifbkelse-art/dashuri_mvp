import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_auth/src/data/datasources/account_remote_data_source.dart';
import 'package:feature_auth/src/data/repositories/auth_repository_impl.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers/fake_api.dart';

class _Gateway extends Mock implements SessionGateway {}

final _session = AuthSession(userId: 'u1', expiresAt: DateTime.utc(2027));

void main() {
  late FakeApi api;
  late _Gateway gateway;
  late AuthRepositoryImpl repo;

  setUp(() async {
    api = await FakeApi.start();
    gateway = _Gateway();
    repo = AuthRepositoryImpl(gateway, AccountRemoteDataSource(api.client));
  });
  tearDown(() => api.close());

  void otp(Result<AuthSession> result) => when(
    () => gateway.verifyPhoneOtp(
      e164Phone: any(named: 'e164Phone'),
      code: any(named: 'code'),
    ),
  ).thenAnswer((_) async => result);

  Future<Result<AuthSession>> verify() =>
      repo.verifyOtp(e164Phone: '+919000000000', code: '123456');

  test('a fresh sign-in cancels a pending account deletion', () async {
    otp(Success(_session));
    api.status = 204;
    expect(await verify(), isA<Success<AuthSession>>());
    expect(api.last.method, 'POST');
    expect(api.last.uri.path, '/v1/me/deletion-requests/cancel');
  });

  test('the sign-in still succeeds when the cancel call fails', () async {
    otp(Success(_session));
    api.status = 500;
    expect(await verify(), isA<Success<AuthSession>>());
  });

  test('a wrong code cancels nothing', () async {
    otp(const Err(NetworkFailure()));
    expect(await verify(), isA<Err<AuthSession>>());
    expect(api.requests, isEmpty);
  });
}
