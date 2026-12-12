import 'package:dashuri_core/dashuri_core.dart';

import '../repositories/host_repository.dart';

/// Removes one of the host's photos. At least one approved photo always
/// stays: the server answers `last_photo` for the only one.
// Not final: application tests mock use cases.
class DeleteHostPhoto implements UseCase<void, String> {
  const DeleteHostPhoto(this._repository);

  final HostRepository _repository;

  @override
  Future<Result<void>> call(String photoId) => _repository.deletePhoto(photoId);
}
