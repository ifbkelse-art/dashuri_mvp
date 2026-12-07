import 'dart:convert';
import 'dart:typed_data';

/// Whether a picture file says it was made or edited with generative AI.
///
/// Looks for the marks AI tools write into the file: the IPTC "digital
/// source type" (also inside C2PA content credentials), Stable Diffusion and
/// ComfyUI settings, and generator names.
///
/// A deterrent, not proof: a screenshot or a re-save removes these marks.
/// Impersonation is caught by the Verified Host check (face video and live
/// photo compared by staff). Content credentials alone are NOT a reason to
/// refuse: real cameras write them too.
bool looksAiGenerated(Uint8List bytes) {
  var text = latin1.decode(bytes).toLowerCase();
  if (_marked(text)) return true;
  // Some tools store the settings as UTF-16 (a zero between letters).
  if (text.contains('\u0000s\u0000t\u0000e\u0000p\u0000s')) {
    text = text.replaceAll('\u0000', '');
    return _marked(text);
  }
  return false;
}

const _marks = [
  // IPTC DigitalSourceType: fully generated, or composited with AI.
  'trainedalgorithmicmedia',
  // PNG text chunks written by Stable Diffusion front ends and ComfyUI.
  'textparameters\u0000',
  'itxtparameters\u0000',
  'textworkflow\u0000',
  // Generator names in EXIF/XMP/C2PA.
  'midjourney',
  'stable diffusion',
  'stablediffusion',
  'dall-e',
  'adobe firefly',
  'adobe_firefly',
  'novelai',
  'comfyui',
  'invokeai',
  'made with google ai',
];

bool _marked(String text) =>
    _marks.any(text.contains) ||
    // Stable Diffusion settings in a JPEG/WebP comment.
    (text.contains('negative prompt:') && text.contains('sampler:')) ||
    (text.contains('steps: ') && text.contains('cfg scale: '));
