import 'package:dashuri_core/dashuri_core.dart';

import '../repositories/call_repository.dart';

/// POST /v1/calls/{callId}/presence: the app is still in the call.
// Not final: application tests mock use cases.
class SendCallPresence
    implements UseCase<void, ({String callId, bool videoOn})> {
  const SendCallPresence(this._repository);

  final CallRepository _repository;

  @override
  Future<Result<void>> call(({String callId, bool videoOn}) input) =>
      _repository.sendPresence(input.callId, videoOn: input.videoOn);
}
