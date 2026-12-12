import 'package:equatable/equatable.dart';

/// The signed-in user's own profile (GET /v1/me/profile), as the host
/// application needs it (H09, H23).
final class HostProfile extends Equatable {
  const HostProfile({
    required this.userId,
    required this.displayName,
    required this.bio,
    required this.languages,
    required this.photoUrls,
    required this.isHost,
    required this.level,
    this.photoIds = const [],
  });

  final String userId;
  final String displayName;
  final String? bio;
  final List<String> languages;
  final List<String> photoUrls;

  /// Ids of [photoUrls], in the same order (own profile `photos`; empty from
  /// a server that doesn't send them, which hides "Remove photo").
  final List<String> photoIds;
  final bool isHost;
  final int level;

  String? get coverPhotoUrl => photoUrls.isEmpty ? null : photoUrls.first;

  /// Photos can be removed one by one, but at least one approved photo
  /// always stays (the server refuses the last one: `last_photo`).
  bool get canRemovePhotos =>
      photoIds.length == photoUrls.length && photoUrls.length > 1;

  /// This profile without the photo [photoId].
  HostProfile withoutPhoto(String photoId) {
    final i = photoIds.indexOf(photoId);
    if (i < 0) return this;
    return HostProfile(
      userId: userId,
      displayName: displayName,
      bio: bio,
      languages: languages,
      photoUrls: [...photoUrls]..removeAt(i),
      photoIds: [...photoIds]..removeAt(i),
      isHost: isHost,
      level: level,
    );
  }

  @override
  List<Object?> get props => [
    userId,
    displayName,
    bio,
    languages,
    photoUrls,
    photoIds,
    isHost,
    level,
  ];
}
