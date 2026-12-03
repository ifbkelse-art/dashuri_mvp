import 'package:dashuri_core/dashuri_core.dart';

import '../entities/discovery_home.dart';
import '../repositories/discovery_repository.dart';

/// Greeting name, balance and online count, read in parallel. Parts that
/// fail are left empty.
// Not final: application tests mock use cases.
class GetDiscoveryHome implements UseCase<DiscoveryHome, NoInput> {
  const GetDiscoveryHome(this._repository);

  final DiscoveryRepository _repository;

  @override
  Future<Result<DiscoveryHome>> call(NoInput input) async {
    final name = _repository.myDisplayName();
    final balance = _repository.availableDiamonds();
    final online = _repository.onlineCount();
    T? ok<T>(Result<T> r) => r is Success<T> ? r.value : null;
    return Success(
      DiscoveryHome(
        displayName: ok(await name),
        availableDiamonds: ok(await balance),
        onlineCount: ok(await online),
      ),
    );
  }
}
