import 'dart:typed_data';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_host/feature_host.dart' as host;
import 'package:feature_profile/feature_profile.dart' as profile;
import 'package:flutter_image_compress/flutter_image_compress.dart';
import 'package:image_picker/image_picker.dart';

import 'ai_image_check.dart';

/// Picks one profile photo from the gallery. The original file is checked
/// for AI-generator marks (throws [PhotoRejected]), then downscaled to a
/// JPEG on the device (about 1600 px, quality 85), which also drops the
/// photo's metadata, including any location. Returns null on cancel.
Future<(List<int>, String)?> _pick(ImagePicker picker) async {
  final file = await picker.pickImage(
    source: ImageSource.gallery,
    requestFullMetadata: false,
  );
  if (file == null) return null;
  final original = await file.readAsBytes();
  if (looksAiGenerated(original)) throw const PhotoRejected.aiGenerated();
  final small = await FlutterImageCompress.compressWithList(
    original,
    minWidth: 1600,
    minHeight: 1600,
    quality: 85,
  );
  return (small, 'image/jpeg');
}

/// Profile (S02) photo picker backed by the platform photo picker.
final class DevicePhotoPicker implements profile.PhotoPicker {
  DevicePhotoPicker([ImagePicker? picker]) : _picker = picker ?? ImagePicker();
  final ImagePicker _picker;

  @override
  Future<profile.PickedPhoto?> pick() async {
    final picked = await _pick(_picker);
    if (picked == null) return null;
    return profile.PickedPhoto(bytes: picked.$1, contentType: picked.$2);
  }
}

/// Host profile setup (H09) photo picker.
final class DeviceHostPhotoPicker implements host.HostPhotoPicker {
  DeviceHostPhotoPicker([ImagePicker? picker])
    : _picker = picker ?? ImagePicker();
  final ImagePicker _picker;

  @override
  Future<host.PickedPhoto?> pickPhoto() async {
    final picked = await _pick(_picker);
    if (picked == null) return null;
    return host.PickedPhoto(
      bytes: Uint8List.fromList(picked.$1),
      contentType: picked.$2,
    );
  }
}

/// Verified Host evidence: a short front-camera face video and a live
/// selfie, both from the camera (never the gallery). Uploaded to a PRIVATE
/// bucket for staff review; nothing is processed on the device.
final class DeviceVerificationMediaPicker
    implements host.VerificationMediaPicker {
  DeviceVerificationMediaPicker([ImagePicker? picker])
    : _picker = picker ?? ImagePicker();
  final ImagePicker _picker;

  @override
  Future<host.PickedPhoto?> recordFaceVideo() async {
    final file = await _picker.pickVideo(
      source: ImageSource.camera,
      preferredCameraDevice: CameraDevice.front,
      maxDuration: const Duration(seconds: 10),
    );
    if (file == null) return null;
    final name = file.name.toLowerCase();
    return host.PickedPhoto(
      bytes: await file.readAsBytes(),
      contentType: name.endsWith('.mov') ? 'video/quicktime' : 'video/mp4',
    );
  }

  @override
  Future<host.PickedPhoto?> takeLivePhoto() async {
    final file = await _picker.pickImage(
      source: ImageSource.camera,
      preferredCameraDevice: CameraDevice.front,
      maxWidth: 2000,
      maxHeight: 2000,
      imageQuality: 90,
      requestFullMetadata: false,
    );
    if (file == null) return null;
    final name = file.name.toLowerCase();
    return host.PickedPhoto(
      bytes: await file.readAsBytes(),
      contentType: name.endsWith('.png') ? 'image/png' : 'image/jpeg',
    );
  }
}
