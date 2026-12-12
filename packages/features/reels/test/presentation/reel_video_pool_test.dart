import 'package:feature_reels/feature_reels.dart';
import 'package:feature_reels/src/presentation/widgets/reel_video_pool.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';

final class _Video extends ChangeNotifier implements ReelVideoController {
  _Video(this.url, this.kind);

  final String url;
  final String kind;

  @override
  ReelVideoState get value => const ReelVideoState(initialized: true);
  @override
  Future<void> initialize() async {}
  @override
  Future<void> play() async {}
  @override
  Future<void> pause() async {}
  @override
  Future<void> setVolume(double volume) async {}
  @override
  Future<void> setLooping(bool looping) async {}
  @override
  Future<void> seekTo(Duration position) async {}
  @override
  Widget view() => const SizedBox();
  @override
  // ignore: must_call_super
  Future<void> dispose() async {}
}

void main() {
  test('upcoming reels open through the download-first factory', () {
    final opened = <_Video>[];
    final pool = ReelVideoPool(
      (url) => (opened..add(_Video(url, 'stream'))).last,
      createWarm: (url) => (opened..add(_Video(url, 'download'))).last,
    );
    pool.warm(['a', 'b', 'c']);
    expect(
      [for (final v in opened) '${v.url}:${v.kind}'],
      ['a:download', 'b:download'],
    );
    // The reel on screen that was not preloaded streams at once.
    pool.acquire('z');
    expect(opened.last.kind, 'stream');
    // A preloaded reel is reused, not opened again.
    pool.acquire('a');
    expect(opened, hasLength(3));
  });

  test('cache key ignores the changing signature', () {
    expect(
      ReelVideoCache.keyFor(
        'https://r2.example/reels/r1/play.mp4?X-Amz-Signature=1',
      ),
      ReelVideoCache.keyFor(
        'https://r2.example/reels/r1/play.mp4?X-Amz-Signature=2',
      ),
    );
  });
}
