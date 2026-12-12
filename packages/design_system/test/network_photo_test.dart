import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('cache key drops the changing signature', () {
    const a =
        'https://x.supabase.co/storage/v1/object/sign/photos/u1/p1.jpg?token=abc';
    const b =
        'https://x.supabase.co/storage/v1/object/sign/photos/u1/p1.jpg?token=xyz';
    expect(DashuriPhotoCache.keyFor(a), DashuriPhotoCache.keyFor(b));
    expect(
      DashuriPhotoCache.keyFor(a),
      'https://x.supabase.co/storage/v1/object/sign/photos/u1/p1.jpg',
    );
    expect(
      DashuriPhotoCache.keyFor(
        'https://r2.example/reels/r1/thumb.jpg?X-Amz-Signature=1',
      ),
      isNot(
        DashuriPhotoCache.keyFor(
          'https://r2.example/reels/r2/thumb.jpg?X-Amz-Signature=1',
        ),
      ),
    );
  });

  testWidgets('a small photo is decoded at its shown size', (tester) async {
    await tester.pumpWidget(
      const MediaQuery(
        data: MediaQueryData(devicePixelRatio: 3),
        child: Center(
          child: NetworkPhoto(
            'https://a.example/p.jpg',
            width: 48,
            height: 48,
            errorBuilder: _blank,
          ),
        ),
      ),
    );
    final image = tester.widget<Image>(find.byType(Image));
    final resize = image.image as ResizeImage;
    expect(resize.width, 144);
    expect(resize.height, isNull);
  });

  testWidgets('a zoomable photo keeps full resolution', (tester) async {
    await tester.pumpWidget(
      const Center(
        child: NetworkPhoto(
          'https://a.example/p.jpg',
          decodeAtFullSize: true,
          errorBuilder: _blank,
        ),
      ),
    );
    final image = tester.widget<Image>(find.byType(Image));
    expect(image.image, isA<NetworkImage>());
  });
}

Widget _blank(BuildContext _, Object _, StackTrace? _) => const SizedBox();
