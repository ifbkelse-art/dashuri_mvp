import 'dart:io';

import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_cache_manager/flutter_cache_manager.dart';

/// App-wide photo cache.
///
/// Every photo URL from the server is signed and its token changes on each
/// load, so caching by URL would never hit. Files are kept by their path
/// (the URL without the query). The server gives every upload a new path,
/// so a changed photo is never served from an old file.
abstract final class DashuriPhotoCache {
  /// Photos kept on the device: up to [maxFiles] files, each for [keepFor]
  /// since last use.
  static const maxFiles = 400;
  static const keepFor = Duration(days: 14);

  static final CacheManager manager = CacheManager(
    Config(
      'dashuri_photos',
      stalePeriod: keepFor,
      maxNrOfCacheObjects: maxFiles,
    ),
  );

  /// Off under `flutter test` (no platform storage there): plain network
  /// images, so widget tests behave as before.
  static bool enabled = !_inFlutterTest;

  static final bool _inFlutterTest = () {
    try {
      return Platform.environment.containsKey('FLUTTER_TEST');
    } on Object {
      return false;
    }
  }();

  /// The cache key for [url]: scheme, host and path, without the signature.
  static String keyFor(String url) {
    final u = Uri.tryParse(url);
    if (u == null || !u.hasScheme) return url;
    return '${u.scheme}://${u.authority}${u.path}';
  }

  /// An image provider for [url], decoded no larger than [decodeWidth] ×
  /// [decodeHeight] physical pixels (saves memory for small avatars).
  static ImageProvider provider(
    String url, {
    int? decodeWidth,
    int? decodeHeight,
  }) {
    final ImageProvider base = enabled
        ? CachedNetworkImageProvider(
            url,
            cacheKey: keyFor(url),
            cacheManager: manager,
          )
        : NetworkImage(url);
    return ResizeImage.resizeIfNeeded(decodeWidth, decodeHeight, base);
  }
}

/// A network photo, cached on disk by [DashuriPhotoCache] and decoded at
/// the size it is shown ([width]/[height] in logical pixels).
///
/// A drop-in for `Image.network(url, ...)` in Dashuri screens.
class NetworkPhoto extends StatelessWidget {
  const NetworkPhoto(
    this.url, {
    super.key,
    this.width,
    this.height,
    this.fit,
    this.errorBuilder,
    this.loadingBuilder,
    this.semanticLabel,
    this.excludeFromSemantics = false,
    this.gaplessPlayback = false,
    this.decodeAtFullSize = false,
  });

  final String url;
  final double? width;
  final double? height;
  final BoxFit? fit;
  final ImageErrorWidgetBuilder? errorBuilder;
  final ImageLoadingBuilder? loadingBuilder;
  final String? semanticLabel;
  final bool excludeFromSemantics;
  final bool gaplessPlayback;

  /// Keep full resolution (a zoomable full-screen photo).
  final bool decodeAtFullSize;

  @override
  Widget build(BuildContext context) {
    if (decodeAtFullSize) return _image(null, null);
    return LayoutBuilder(
      builder: (context, box) {
        final dpr = MediaQuery.maybeDevicePixelRatioOf(context) ?? 2;
        final w = width ?? (box.hasBoundedWidth ? box.maxWidth : null);
        final h = height ?? (box.hasBoundedHeight ? box.maxHeight : null);
        // Decode by the longer side only, so the photo keeps its shape and
        // still covers the box after cropping.
        int? px(double? v) =>
            v == null || !v.isFinite || v <= 0 ? null : (v * dpr).ceil();
        final dw = px(w), dh = px(h);
        if (dw == null || dh == null) return _image(dw, dh);
        return dw >= dh ? _image(dw, null) : _image(null, dh);
      },
    );
  }

  Widget _image(int? decodeWidth, int? decodeHeight) => Image(
    image: DashuriPhotoCache.provider(
      url,
      decodeWidth: decodeWidth,
      decodeHeight: decodeHeight,
    ),
    width: width,
    height: height,
    fit: fit,
    errorBuilder: errorBuilder,
    loadingBuilder: loadingBuilder,
    semanticLabel: semanticLabel,
    excludeFromSemantics: excludeFromSemantics,
    gaplessPlayback: gaplessPlayback,
  );
}
