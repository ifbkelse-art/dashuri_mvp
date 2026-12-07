import 'dart:convert';
import 'dart:typed_data';

import 'package:dashuri_mobile/app/platform/ai_image_check.dart';
import 'package:flutter_test/flutter_test.dart';

Uint8List file(String metadata) => Uint8List.fromList([
  0xFF, 0xD8, 0xFF, 0xE1, //
  ...latin1.encode(metadata),
  0x00, 0x12, 0x34, 0x56, 0xFF, 0xD9,
]);

void main() {
  test('AI marks are recognised', () {
    for (final m in [
      '<Iptc4xmpExt:DigitalSourceType>http://cv.iptc.org/newscodes/'
          'digitalsourcetype/trainedAlgorithmicMedia',
      'digitalsourcetype/compositeWithTrainedAlgorithmicMedia',
      'tEXtparameters\u0000a portrait, Steps: 20',
      'a woman\nNegative prompt: blurry\nSteps: 30, Sampler: Euler a',
      'Software: Midjourney',
      'c2pa claim_generator DALL-E 3',
      'Made with Google AI',
    ]) {
      expect(looksAiGenerated(file(m)), isTrue, reason: m);
    }
  });

  test('UTF-16 settings are recognised', () {
    final wide = 'Steps: 20, CFG scale: 7'.split('').join('\u0000');
    expect(looksAiGenerated(file('UNICODE\u0000\u0000$wide')), isTrue);
  });

  test('ordinary and camera-signed photos pass', () {
    for (final m in [
      'Exif Google Pixel 8a HDR+ 1.0',
      'samsung SM-M127G',
      'c2pa claim_generator Leica M11-P digitalsourcetype/digitalCapture',
      'Adobe Photoshop 26.0',
      'my steps: 20 to a better day',
    ]) {
      expect(looksAiGenerated(file(m)), isFalse, reason: m);
    }
  });
}
