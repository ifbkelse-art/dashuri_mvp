import 'dart:async';
import 'dart:io';

import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';
import 'package:flutter_cache_manager/flutter_cache_manager.dart';
import 'package:video_player/video_player.dart';

import '../../domain/entities/reel.dart';
import 'reel_player.dart';
import 'reel_video_pool.dart';

/// What the reel player needs to know about a video (a seam over
/// `VideoPlayerValue`, so widget tests need no platform player).
final class ReelVideoState {
  const ReelVideoState({
    this.initialized = false,
    this.playing = false,
    this.buffering = false,
    this.hasError = false,
    this.position = Duration.zero,
    this.duration = Duration.zero,
    this.aspectRatio = 9 / 16,
  });

  final bool initialized;
  final bool playing;
  final bool buffering;
  final bool hasError;
  final Duration position;
  final Duration duration;
  final double aspectRatio;
}

/// The controller operations the reel player uses.
abstract interface class ReelVideoController implements Listenable {
  ReelVideoState get value;
  Future<void> initialize();
  Future<void> play();
  Future<void> pause();
  Future<void> setVolume(double volume);
  Future<void> setLooping(bool looping);
  Future<void> seekTo(Duration position);

  /// The video surface.
  Widget view();
  Future<void> dispose();
}

typedef ReelVideoControllerFactory = ReelVideoController Function(String url);

/// Reel videos kept on the device, so a reel seen again (or preloaded)
/// plays from disk instead of the network.
///
/// Reel URLs are short-lived signed links; files are kept by the link's
/// path (`reels/<id>/<file>`), which never changes for a published reel.
abstract final class ReelVideoCache {
  /// Up to [maxFiles] videos (about 5–10 MB each), each for [keepFor] since
  /// last use. The oldest are removed first.
  static const maxFiles = 20;
  static const keepFor = Duration(days: 3);

  static final CacheManager manager = CacheManager(
    Config(
      'dashuri_reels',
      stalePeriod: keepFor,
      maxNrOfCacheObjects: maxFiles,
    ),
  );

  /// Cache key: the URL without its signature.
  static String keyFor(String url) {
    final u = Uri.tryParse(url);
    if (u == null || !u.hasScheme) return url;
    return '${u.scheme}://${u.authority}${u.path}';
  }
}

/// [ReelVideoController] over `video_player` (ExoPlayer on Android).
///
/// Plays from [ReelVideoCache] when the reel is already on the device.
/// Otherwise an upcoming reel ([downloadFirst]) is downloaded to the cache
/// and played from disk, while the reel on screen streams at once (never
/// both, so a reel is not fetched twice).
final class _PlatformReelVideoController implements ReelVideoController {
  _PlatformReelVideoController(this._url, {this.downloadFirst = false});

  /// Opens upcoming reels: download to the device, then play from disk.
  static ReelVideoController warm(String url) =>
      _PlatformReelVideoController(url, downloadFirst: true);

  final String _url;
  final bool downloadFirst;
  VideoPlayerController? _c;
  final _listeners = <VoidCallback>[];
  bool _disposed = false;

  @override
  ReelVideoState get value {
    final c = _c;
    if (c == null) return const ReelVideoState();
    final v = c.value;
    return ReelVideoState(
      initialized: v.isInitialized,
      playing: v.isPlaying,
      buffering: v.isBuffering,
      hasError: v.hasError,
      position: v.position,
      duration: v.duration,
      aspectRatio: v.isInitialized && v.aspectRatio > 0
          ? v.aspectRatio
          : 9 / 16,
    );
  }

  @override
  void addListener(VoidCallback l) {
    _listeners.add(l);
    _c?.addListener(l);
  }

  @override
  void removeListener(VoidCallback l) {
    _listeners.remove(l);
    _c?.removeListener(l);
  }

  @override
  Future<void> initialize() async {
    final key = ReelVideoCache.keyFor(_url);
    File? file;
    try {
      file = (await ReelVideoCache.manager.getFileFromCache(key))?.file;
      if (file == null && downloadFirst) {
        file = await ReelVideoCache.manager.getSingleFile(_url, key: key);
      }
    } on Object {
      file = null; // storage or download problem: stream instead
    }
    if (_disposed) throw StateError('disposed');
    final c = file != null
        ? VideoPlayerController.file(
            file,
            videoPlayerOptions: VideoPlayerOptions(),
          )
        : VideoPlayerController.networkUrl(
            Uri.parse(_url),
            // Stops other apps' audio while a reel plays sound.
            videoPlayerOptions: VideoPlayerOptions(),
          );
    _c = c;
    _listeners.forEach(c.addListener);
    try {
      await c.initialize();
    } on Object {
      // A damaged cached file: forget it so the next open streams again.
      if (file != null) unawaited(ReelVideoCache.manager.removeFile(key));
      rethrow;
    }
  }

  @override
  Future<void> play() async => _c?.play();
  @override
  Future<void> pause() async => _c?.pause();
  @override
  Future<void> setVolume(double volume) async => _c?.setVolume(volume);
  @override
  Future<void> setLooping(bool looping) async => _c?.setLooping(looping);
  @override
  Future<void> seekTo(Duration position) async => _c?.seekTo(position);
  @override
  Widget view() {
    final c = _c;
    return c == null ? const SizedBox.shrink() : VideoPlayer(c);
  }

  @override
  Future<void> dispose() async {
    _disposed = true;
    _listeners.clear();
    await _c?.dispose();
  }
}

/// Real playback for Reels (progressive MP4 from short-lived R2 URLs).
///
/// Memory and data: a video is open only for the active reel and the next
/// [ReelVideoPool.maxWarm] reels (preloaded, paused, silent, so a swipe
/// starts at once); every other reel holds none.
///
/// The video is shown whole, in its own shape (never zoomed or cropped),
/// centred on black.
///
/// Playback stops when the reel is not active, the user paused, the app is
/// in the background, or the feed is not on screen (another tab, or a route
/// pushed on top such as an incoming call or a creator profile: both turn
/// [TickerMode] off for the feed).
final class VideoPlayerReelFactory implements ReelPlayerFactory {
  VideoPlayerReelFactory({ReelVideoControllerFactory? create})
    : pool = create != null
          ? ReelVideoPool(create)
          : ReelVideoPool(
              _PlatformReelVideoController.new,
              createWarm: _PlatformReelVideoController.warm,
            );

  /// The open videos, shared by every reel page.
  final ReelVideoPool pool;

  @override
  void warm(List<ReelPlayback> upcoming) =>
      pool.warm(upcoming.map((p) => p.url));

  @override
  Widget build({
    required ReelPlayback playback,
    required bool active,
    required bool muted,
    required bool paused,
    required ReelPlayerCallbacks callbacks,
    bool preload = false,
  }) => ReelVideoPlayer(
    key: ValueKey(playback.url),
    playback: playback,
    active: active,
    preload: preload,
    muted: muted,
    paused: paused,
    callbacks: callbacks,
    pool: pool,
  );
}

class ReelVideoPlayer extends StatefulWidget {
  const ReelVideoPlayer({
    required this.playback,
    required this.active,
    required this.preload,
    required this.muted,
    required this.paused,
    required this.callbacks,
    required this.pool,
    super.key,
  });

  final ReelPlayback playback;
  final bool active, preload, muted, paused;
  final ReelPlayerCallbacks callbacks;
  final ReelVideoPool pool;

  @override
  State<ReelVideoPlayer> createState() => _ReelVideoPlayerState();
}

class _ReelVideoPlayerState extends State<ReelVideoPlayer>
    with WidgetsBindingObserver {
  ReelVideoEntry? _entry;
  ReelVideoPool? _pool; // the pool _entry came from
  ReelVideoController? get _controller => _entry?.controller;
  ReelVideoState _value = const ReelVideoState();
  bool _failed = false;
  bool _foreground = true;
  bool _onScreen = true;
  bool _started = false; // playStarted reported for this activation
  bool _completed = false; // playCompleted reported for this activation

  bool get _wanted => widget.active || widget.preload;
  bool get _shouldPlay =>
      widget.active && !widget.paused && _foreground && _onScreen;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _onScreen = TickerMode.valuesOf(context).enabled;
    _sync();
  }

  @override
  void didUpdateWidget(ReelVideoPlayer old) {
    super.didUpdateWidget(old);
    if (old.active && !widget.active) _endActivation(rewind: true);
    _sync();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _foreground = state == AppLifecycleState.resumed;
    _sync();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    if (widget.active) _endActivation(rewind: false);
    _release();
    super.dispose();
  }

  /// Reports how much was watched when the reel stops being active before
  /// it reached its end; resets the per-activation flags.
  void _endActivation({required bool rewind}) {
    final c = _controller;
    if (_started && !_completed) {
      widget.callbacks.onStopped(_value.position.inMilliseconds);
    }
    _started = false;
    _completed = false;
    if (rewind && c != null && _value.initialized) {
      unawaited(c.pause());
      unawaited(c.seekTo(Duration.zero));
    }
  }

  void _sync() {
    if (!_wanted) {
      _release();
      return;
    }
    final c = _controller ?? (_failed ? null : _open());
    if (c == null || !_value.initialized) return;
    unawaited(c.setVolume(widget.muted || !widget.active ? 0 : 1));
    if (_shouldPlay && !_value.playing) {
      unawaited(c.play());
    } else if (!_shouldPlay && _value.playing) {
      unawaited(c.pause());
    }
  }

  ReelVideoController _open() {
    final e = widget.pool.acquire(widget.playback.url);
    _entry = e;
    _pool = widget.pool;
    e.controller.addListener(_onValue);
    unawaited(_initialize(e));
    return e.controller;
  }

  Future<void> _initialize(ReelVideoEntry e) async {
    try {
      await e.ready; // at once for a preloaded reel
    } on Object {
      if (identical(e, _entry) && mounted) {
        setState(() => _failed = true);
        _release();
      }
      return;
    }
    if (!identical(e, _entry) || !mounted) return;
    _onValue();
    _sync();
  }

  void _onValue() {
    final c = _controller;
    if (c == null || !mounted) return;
    final v = c.value;
    if (v.hasError) {
      _entry?.failed = true;
      setState(() => _failed = true);
      _release();
      return;
    }
    if (widget.active && v.playing && !_started) {
      _started = true;
      widget.callbacks.onStarted();
    }
    // Looping: report the first time the end is reached in this activation.
    final d = v.duration;
    if (widget.active &&
        _started &&
        !_completed &&
        d > Duration.zero &&
        v.position >= d - const Duration(milliseconds: 300)) {
      _completed = true;
      widget.callbacks.onCompleted(d.inMilliseconds);
    }
    final changed =
        v.initialized != _value.initialized ||
        v.buffering != _value.buffering ||
        v.playing != _value.playing;
    _value = v;
    if (changed) setState(() {});
  }

  void _release() {
    final e = _entry;
    if (e == null) return;
    _entry = null;
    _value = const ReelVideoState();
    e.controller.removeListener(_onValue);
    _pool?.release(e);
  }

  void _retry() {
    setState(() => _failed = false);
    _sync();
  }

  @override
  Widget build(BuildContext context) {
    final c = _controller;
    final ready = c != null && _value.initialized;
    return Stack(
      fit: StackFit.expand,
      children: [
        const ColoredBox(color: Colors.black),
        // The poster stays until the first frame can be shown.
        if (!ready && widget.playback.thumbnailUrl.isNotEmpty)
          NetworkPhoto(
            widget.playback.thumbnailUrl,
            fit: BoxFit.contain,
            gaplessPlayback: true,
            errorBuilder: (_, _, _) => const SizedBox.shrink(),
          ),
        if (ready)
          Semantics(
            label: 'Reel video',
            // Whole video in its own shape: black bars, never cropped.
            child: Center(
              child: AspectRatio(
                aspectRatio: _value.aspectRatio,
                child: c.view(),
              ),
            ),
          ),
        if (ready && widget.active)
          Positioned(
            left: 0,
            right: 0,
            bottom: 0,
            child: _Progress(controller: c),
          ),
        if (widget.active && !_failed && (!ready || _value.buffering))
          const Center(
            child: SizedBox.square(
              dimension: 40,
              child: CircularProgressIndicator(
                strokeWidth: 3,
                color: Colors.white70,
                semanticsLabel: 'Loading video',
              ),
            ),
          ),
        if (widget.active && _failed)
          Center(child: _PlaybackError(onRetry: _retry)),
      ],
    );
  }
}

/// Thin bar along the bottom showing how far the reel has played.
class _Progress extends StatelessWidget {
  const _Progress({required this.controller});
  final ReelVideoController controller;

  @override
  Widget build(BuildContext context) => ExcludeSemantics(
    child: AnimatedBuilder(
      animation: controller,
      builder: (_, _) {
        final v = controller.value;
        final total = v.duration.inMilliseconds;
        return LinearProgressIndicator(
          value: total <= 0
              ? 0
              : (v.position.inMilliseconds / total).clamp(0.0, 1.0),
          minHeight: 2,
          color: Colors.white,
          backgroundColor: Colors.white24,
        );
      },
    ),
  );
}

class _PlaybackError extends StatelessWidget {
  const _PlaybackError({required this.onRetry});
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) => Container(
    margin: const EdgeInsets.symmetric(horizontal: DashuriTokens.space6),
    padding: const EdgeInsets.all(DashuriTokens.space4),
    decoration: BoxDecoration(
      color: DashuriColors.mediaScrim,
      borderRadius: BorderRadius.circular(16),
    ),
    child: Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        const Icon(Icons.wifi_off_rounded, color: Colors.white, size: 32),
        const SizedBox(height: DashuriTokens.space2),
        const Text(
          "Couldn't play this reel. Check your connection.",
          textAlign: TextAlign.center,
          style: TextStyle(color: Colors.white),
        ),
        const SizedBox(height: DashuriTokens.space3),
        FilledButton.tonalIcon(
          onPressed: onRetry,
          icon: const Icon(Icons.refresh_rounded),
          label: const Text('Try again'),
        ),
      ],
    ),
  );
}
