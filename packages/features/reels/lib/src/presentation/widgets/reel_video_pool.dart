import 'dart:async';

import 'video_reel_player.dart';

/// Keeps the next reels' videos open (paused, silent) so a swipe starts
/// playing at once instead of waiting for the network.
///
/// The feed says which reels come next ([warm], at most [maxWarm]); a player
/// borrows a video with [acquire] and gives it back with [release]. A video
/// nobody is using and that is not one of the next reels is closed at once,
/// so at most the active reel plus [maxWarm] videos are ever open.
final class ReelVideoPool {
  /// [createWarm] opens videos for upcoming reels ([warm]); it defaults to
  /// [_create]. The app uses it to download upcoming reels to the device
  /// first, so they then play from disk.
  ReelVideoPool(this._create, {ReelVideoControllerFactory? createWarm})
    : _createWarm = createWarm ?? _create;

  /// How many upcoming reels are kept ready.
  static const maxWarm = 2;

  final ReelVideoControllerFactory _create;
  final ReelVideoControllerFactory _createWarm;
  final _entries = <String, ReelVideoEntry>{};
  List<String> _warm = const [];

  /// Opens the videos for [urls] (the next reels, in order) and closes
  /// unused videos that are no longer among them.
  void warm(Iterable<String> urls) {
    _warm = urls.take(maxWarm).toList(growable: false);
    for (final url in _warm) {
      _entries[url] ??= _open(url, warm: true);
    }
    _evict();
  }

  /// Borrows the video for [url], opening it if needed. A video that failed
  /// to open is replaced, so "Try again" really retries.
  ReelVideoEntry acquire(String url) {
    var e = _entries[url];
    if (e != null && e.failed) {
      _close(url, e);
      e = null;
    }
    e ??= _entries[url] = _open(url);
    e.users++;
    return e;
  }

  /// Gives back a video from [acquire]. It stays open only if it is one of
  /// the next reels (paused, silent, at the start).
  void release(ReelVideoEntry e) {
    if (e.users > 0) e.users--;
    if (e.users > 0) return;
    if (!identical(_entries[e.url], e)) {
      unawaited(e.controller.dispose()); // replaced while borrowed
      return;
    }
    if (_warm.contains(e.url) && !e.failed) {
      final c = e.controller;
      unawaited(c.setVolume(0));
      unawaited(c.pause());
      unawaited(c.seekTo(Duration.zero));
      return;
    }
    _close(e.url, e);
  }

  /// Closes every video nobody is using (the feed left the screen).
  void clear() => warm(const []);

  /// Videos currently open (for tests).
  int get openCount => _entries.length;

  ReelVideoEntry _open(String url, {bool warm = false}) {
    final c = (warm ? _createWarm : _create)(url);
    final e = ReelVideoEntry._(url, c);
    e.ready = () async {
      try {
        await c.initialize();
        await c.setLooping(true);
        await c.setVolume(0);
      } on Object {
        e.failed = true;
        rethrow;
      }
    }();
    // A preloaded video that fails is simply reopened when it is needed.
    unawaited(e.ready.catchError((Object _) {}));
    return e;
  }

  void _evict() {
    final drop = [
      for (final MapEntry(:key, :value) in _entries.entries)
        if (value.users == 0 && !_warm.contains(key)) key,
    ];
    for (final url in drop) {
      _close(url, _entries[url]!);
    }
  }

  void _close(String url, ReelVideoEntry e) {
    if (identical(_entries[url], e)) _entries.remove(url);
    if (e.users == 0) unawaited(e.controller.dispose());
  }
}

/// One open video in a [ReelVideoPool].
final class ReelVideoEntry {
  ReelVideoEntry._(this.url, this.controller);

  final String url;
  final ReelVideoController controller;

  /// Completes when the video can play; fails if it could not be opened.
  late final Future<void> ready;
  bool failed = false;
  int users = 0;
}
