import 'dart:convert';
import 'dart:io';

import 'package:dashuri_network/dashuri_network.dart';
// ignore: implementation_imports
import 'package:feature_host/src/application/host_payout_method_cubit.dart';
// ignore: implementation_imports
import 'package:feature_host/src/data/datasources/host_payout_method_remote_data_source.dart';
// ignore: implementation_imports
import 'package:feature_host/src/domain/entities/payout_method.dart';
// ignore: implementation_imports
import 'package:feature_host/src/domain/usecases/get_payout_method.dart';
// ignore: implementation_imports
import 'package:feature_host/src/domain/usecases/set_payout_method.dart';
import 'package:flutter_test/flutter_test.dart';

final class _Tokens implements AccessTokenProvider {
  @override
  Future<String?> accessToken() async => 'token-1';
}

/// Minimal fake Go API on loopback.
final class _Server {
  late HttpServer _server;
  final requests =
      <({String method, Map<String, String> headers, String body})>[];
  final routes = <String, (int, Object?)>{};

  Uri get baseUrl => Uri.parse('http://127.0.0.1:${_server.port}');

  Future<void> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server.listen((req) async {
      final body = await utf8.decodeStream(req);
      final headers = <String, String>{};
      req.headers.forEach((k, v) => headers[k] = v.join(','));
      requests.add((method: req.method, headers: headers, body: body));
      final (status, json) =
          routes['${req.method} ${req.uri.path}'] ??
          (404, {'code': 'not_found'});
      req.response.statusCode = status;
      if (json != null) {
        req.response.headers.contentType = status >= 400
            ? ContentType('application', 'problem+json')
            : ContentType.json;
        req.response.write(jsonEncode(json));
      }
      await req.response.close();
    });
  }

  Future<void> stop() => _server.close(force: true);
}

const _saved = {
  'method': 'vpa',
  'holder_name': 'Rita Sharma',
  'vpa': 'ri****@oksbi',
  'account_last4': null,
  'validation_status': 'completed',
  'name_review': 'pending',
  'status': 'active',
  'verified': false,
};

void main() {
  late _Server server;
  late HostPayoutMethodRemoteDataSource source;

  setUp(() async {
    server = _Server();
    await server.start();
    source = HostPayoutMethodRemoteDataSource(
      ApiClient(baseUrl: server.baseUrl, tokens: _Tokens()),
    );
  });
  tearDown(() => server.stop());

  test('rules match the server', () {
    expect(PayoutMethodRules.validVpa(' Rita.S@OkSBI '), isTrue);
    expect(PayoutMethodRules.validVpa('rita'), isFalse);
    expect(PayoutMethodRules.validVpa('rita@ok1'), isFalse);
    expect(PayoutMethodRules.validName('Rita  Sharma'), isTrue);
    expect(PayoutMethodRules.validName('R1ta'), isFalse);
  });

  test('no method yet (404) shows the add state', () async {
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
    );
    await cubit.load();
    expect(cubit.state.phase, PayoutMethodPhase.viewing);
    expect(cubit.state.method, isNull);
  });

  test('before withdrawals open nothing is requested', () async {
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
      payoutsEnabled: false,
    );
    await cubit.load();
    expect(cubit.state.phase, PayoutMethodPhase.disabled);
    expect(server.requests, isEmpty);
  });

  test('invalid input is caught before any request', () async {
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
    )..edit();
    await cubit.save(holderName: '1', vpa: 'not-a-upi-id');
    expect(cubit.state.phase, PayoutMethodPhase.editing);
    expect(cubit.state.nameError && cubit.state.vpaError, isTrue);
    expect(server.requests, isEmpty);
  });

  test('saving sends a normalized UPI id with an idempotency key', () async {
    server.routes['PUT /v1/host/payout-method'] = (200, _saved);
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
    )..edit();
    await cubit.save(holderName: '  Rita   Sharma ', vpa: ' Rita.S@OkSBI ');
    expect(cubit.state.phase, PayoutMethodPhase.viewing);
    expect(cubit.state.justSaved, isTrue);
    expect(cubit.state.method?.display, 'UPI ri****@oksbi');
    expect(cubit.state.method?.verified, isFalse);
    final req = server.requests.single;
    expect(req.method, 'PUT');
    expect(req.headers['idempotency-key'], isNotEmpty);
    expect(jsonDecode(req.body), {
      'method': 'vpa',
      'holder_name': 'Rita Sharma',
      'vpa': 'rita.s@oksbi',
    });
  });

  test('a refused UPI id keeps the form and reuses the key on retry', () async {
    server.routes['PUT /v1/host/payout-method'] = (
      409,
      {'code': 'business_rule', 'rule': 'payout_method_in_use', 'detail': 'x'},
    );
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
    )..edit();
    await cubit.save(holderName: 'Rita Sharma', vpa: 'shared@oksbi');
    expect(cubit.state.phase, PayoutMethodPhase.editing);
    expect(cubit.state.failure?.code, 'payout_method_in_use');
    await cubit.save(holderName: 'Rita Sharma', vpa: 'shared@oksbi');
    expect(
      server.requests[0].headers['idempotency-key'],
      server.requests[1].headers['idempotency-key'],
    );
  });

  test('server validation errors mark the right field', () async {
    server.routes['PUT /v1/host/payout-method'] = (
      422,
      {
        'code': 'validation_failed',
        'errors': [
          {'field': 'vpa', 'reason': 'invalid'},
        ],
      },
    );
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
    )..edit();
    await cubit.save(holderName: 'Rita Sharma', vpa: 'rita@oksbi');
    expect(cubit.state.vpaError, isTrue);
    expect(cubit.state.nameError, isFalse);
  });

  test('a bank account is typed twice and sent normalized', () async {
    server.routes['PUT /v1/host/payout-method'] = (
      200,
      {
        ..._saved,
        'method': 'bank_account',
        'vpa': null,
        'account_last4': '9012',
      },
    );
    final cubit = HostPayoutMethodCubit(
      GetPayoutMethod(source),
      SetPayoutMethod(source),
    )..edit();
    await cubit.saveBank(
      holderName: 'Rita Sharma',
      accountNumber: '123456789012',
      confirmAccountNumber: '123456789013',
      ifsc: 'bad',
    );
    expect(cubit.state.confirmError && cubit.state.ifscError, isTrue);
    expect(server.requests, isEmpty);

    await cubit.saveBank(
      holderName: 'Rita Sharma',
      accountNumber: '1234 5678 9012',
      confirmAccountNumber: '123456789012',
      ifsc: ' sbin0001234 ',
    );
    expect(cubit.state.method?.display, 'Bank account ending 9012');
    expect(jsonDecode(server.requests.single.body), {
      'method': 'bank_account',
      'holder_name': 'Rita Sharma',
      'account_number': '123456789012',
      'ifsc': 'SBIN0001234',
    });
  });
}
