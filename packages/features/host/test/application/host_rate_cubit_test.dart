import 'package:bloc_test/bloc_test.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_host/feature_host.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers.dart';

void main() {
  late MockGetHostStatus getStatus;

  setUpAll(registerHostFallbacks);
  setUp(() => getStatus = MockGetHostStatus());

  test('Beans per minute at every level price (0.6 Beans per Diamond)', () {
    expect(BeanRules.levelPrices, [600, 900, 1200, 1800, 2400]);
    expect(BeanRules.levelPrices.map(BeanRules.beansPerMinute).toList(), [
      360,
      540,
      720,
      1080,
      1440,
    ]);
  });

  blocTest<HostRateCubit, HostRateState>(
    'load shows the price the server set for the level',
    setUp: () => when(
      () => getStatus(any()),
    ).thenAnswer((_) async => const Success(approvedOffline)),
    build: () => HostRateCubit(getStatus),
    act: (c) => c.load(),
    expect: () => [
      const HostRateState(),
      isA<HostRateState>()
          .having((s) => s.status, 'status', HostRateStatus.ready)
          .having((s) => s.rate, 'rate', 2400)
          .having((s) => s.beansPerMinute, 'beans', 1440),
    ],
  );

  blocTest<HostRateCubit, HostRateState>(
    'load failure',
    setUp: () => when(
      () => getStatus(any()),
    ).thenAnswer((_) async => const Err(NetworkFailure())),
    build: () => HostRateCubit(getStatus),
    act: (c) => c.load(),
    expect: () => [
      const HostRateState(),
      const HostRateState(
        status: HostRateStatus.loadFailed,
        failure: NetworkFailure(),
      ),
    ],
  );
}
