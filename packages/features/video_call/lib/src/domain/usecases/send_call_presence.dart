import 'package:dashuri_core/dashuri_core.dart';

import '../repositories/call_repository.dart';

/// Input for [SendCallPresence]. [away]: the app is in the background.
typedef CallPresence = ({String callId, bool videoOn, bool away});

/// POST /v1/calls/{callId}/presence: the app is still in the call.
// Not final: application tests mock use cases.
class SendCallPresence implements UseCase<void, CallPresence> {
  const SendCallPresence(this._repository);

  final CallRepository _repository;

  @override
  Future<Result<void>> call(CallPresence input) => _repository.sendPresence(
    input.callId,
    videoOn: input.videoOn,
    away: input.away,
  );
}
