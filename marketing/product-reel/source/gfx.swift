import AppKit
import CoreText
let S = "/private/tmp/claude-501/-Users-balakumaaranbharathiyar--claude-spares-spare-ZakbGM/97c4582b-47b4-421a-a8e9-0551feed8f31/scratchpad/reel"
for f in ["InstrumentSerif","Manrope500","Manrope600"] {
  CTFontManagerRegisterFontsForURL(URL(fileURLWithPath: "\(S)/fonts/\(f).ttf") as CFURL, .process, nil)
}
func canvas(_ w: Int, _ h: Int, _ draw: () -> Void) -> NSBitmapImageRep {
  let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: w, pixelsHigh: h, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
  NSGraphicsContext.saveGraphicsState(); NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep); draw(); NSGraphicsContext.restoreGraphicsState(); return rep
}
func save(_ r: NSBitmapImageRep, _ name: String) { try! r.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: "\(S)/gfx/\(name).png")) }
let cream = NSColor(srgbRed: 0.988, green: 0.98, blue: 0.969, alpha: 1)
let rose = NSColor(srgbRed: 0.86, green: 0.6, blue: 0.68, alpha: 1)
// text: centred lines in a 1080-wide box
func text(_ name: String, _ lines: [(String, String, CGFloat, CGFloat, NSColor)], h: Int, glow: CGFloat = 0, gap: CGFloat = 14) {
  let r = canvas(1080, h) {
    var strs: [NSAttributedString] = []
    for (t, font, size, kern, col) in lines {
      let sh = NSShadow(); sh.shadowBlurRadius = glow; sh.shadowOffset = .zero
      sh.shadowColor = NSColor(srgbRed: 0.75, green: 0.1, blue: 0.25, alpha: glow > 0 ? 0.85 : 0)
      let p = NSMutableParagraphStyle(); p.alignment = .center
      strs.append(NSAttributedString(string: t, attributes: [.font: NSFont(name: font, size: size)!, .foregroundColor: col, .kern: kern, .shadow: sh]))
    }
    let total = strs.map { $0.size().height }.reduce(0, +) + gap * CGFloat(strs.count - 1)
    var y = (CGFloat(h) + total) / 2
    for s in strs { let b = s.size(); y -= b.height; s.draw(at: NSPoint(x: (1080 - b.width + (s.attribute(.kern, at: 0, effectiveRange: nil) as! CGFloat)) / 2, y: y)); y -= gap }
  }
  save(r, name)
}
let serif = "InstrumentSerif-Regular"
text("cap_hook", [("Somewhere, someone is", serif, 78, 0, cream), ("waiting to meet you.", serif, 78, 0, cream)], h: 320, gap: 2)
text("cap_discover", [("Discover connections.", serif, 74, 0, cream)], h: 200)
text("cap_connect", [("Meet. Connect. Talk.", serif, 74, 0, cream)], h: 200)
text("cap_interact", [("Make every connection", serif, 74, 0, cream), ("meaningful.", serif, 74, 0, cream)], h: 280, gap: 0)
text("cap_diamonds", [("Your experience.", serif, 74, 0, cream), ("Your choice.", serif, 74, 0, rose)], h: 280, gap: 0)
text("word", [("DASHURI", serif, 150, 26, cream)], h: 260, glow: 22)
text("tagline", [("One connection can change everything.", "Manrope-Medium", 36, 1.5, NSColor(srgbRed: 0.93, green: 0.85, blue: 0.87, alpha: 0.92))], h: 100)
// phone: screen 640x1391 (1206x2622 scaled), bezel 18
let sw: CGFloat = 580, sh: CGFloat = 1262, bz: CGFloat = 16
let fw = sw + 2*bz, fh = sh + 2*bz
let frame = canvas(Int(fw) + 80, Int(fh) + 80) {
  let o = NSRect(x: 40, y: 40, width: fw, height: fh)
  let shadow = NSShadow(); shadow.shadowBlurRadius = 40; shadow.shadowOffset = NSSize(width: 0, height: -10); shadow.shadowColor = NSColor(white: 0, alpha: 0.8)
  NSGraphicsContext.saveGraphicsState(); shadow.set()
  let outer = NSBezierPath(roundedRect: o, xRadius: 94, yRadius: 94)
  let inner = NSBezierPath(roundedRect: o.insetBy(dx: bz, dy: bz), xRadius: 80, yRadius: 80)
  outer.append(inner.reversed); NSColor(white: 0.06, alpha: 1).setFill(); outer.fill()
  NSGraphicsContext.restoreGraphicsState()
  NSGraphicsContext.current?.compositingOperation = .clear
  NSBezierPath(roundedRect: o.insetBy(dx: bz, dy: bz), xRadius: 80, yRadius: 80).fill()
  NSGraphicsContext.current?.compositingOperation = .sourceOver
  // titanium edge highlight: a 4px ring only
  let ring = NSBezierPath(roundedRect: o, xRadius: 94, yRadius: 94)
  ring.append(NSBezierPath(roundedRect: o.insetBy(dx: 4, dy: 4), xRadius: 90, yRadius: 90))
  ring.windingRule = .evenOdd
  NSGradient(colors: [NSColor(white: 0.55, alpha: 1), NSColor(srgbRed: 0.35, green: 0.18, blue: 0.24, alpha: 1), NSColor(white: 0.18, alpha: 1), NSColor(white: 0.5, alpha: 1)])!.draw(in: ring, angle: -60)
  // glass sheen
  let g = NSBezierPath(roundedRect: o.insetBy(dx: bz, dy: bz), xRadius: 80, yRadius: 80); NSGraphicsContext.saveGraphicsState(); g.addClip()
  NSGradient(colors: [NSColor(white: 1, alpha: 0.10), NSColor(white: 1, alpha: 0.0), NSColor(white: 1, alpha: 0.0)], atLocations: [0, 0.35, 1], colorSpace: .deviceRGB)!.draw(in: o, angle: -55)
  NSGraphicsContext.restoreGraphicsState()
}
save(frame, "phone_frame")
let mask = canvas(Int(sw), Int(sh)) { NSColor.black.setFill(); NSRect(x: 0, y: 0, width: sw, height: sh).fill(); NSColor.white.setFill(); NSBezierPath(roundedRect: NSRect(x: 0, y: 0, width: sw, height: sh), xRadius: 80, yRadius: 80).fill() }
save(mask, "screen_mask")
// app icon with iOS-style rounded corners, 300px, plus soft shadow
let src = NSImage(contentsOfFile: "/Users/balakumaaranbharathiyar/Development/projects/dashuri_mvp/docs/play-store/icon_512.png")!
let icon = canvas(380, 380) {
  let rr = NSRect(x: 40, y: 40, width: 300, height: 300)
  let sh2 = NSShadow(); sh2.shadowBlurRadius = 36; sh2.shadowOffset = .zero; sh2.shadowColor = NSColor(srgbRed: 0.7, green: 0.1, blue: 0.25, alpha: 0.7)
  NSGraphicsContext.saveGraphicsState(); sh2.set(); NSColor(srgbRed: 0.463, green: 0.11, blue: 0.231, alpha: 1).setFill(); NSBezierPath(roundedRect: rr, xRadius: 68, yRadius: 68).fill(); NSGraphicsContext.restoreGraphicsState()
  NSGraphicsContext.saveGraphicsState(); NSBezierPath(roundedRect: rr, xRadius: 68, yRadius: 68).addClip()
  NSGraphicsContext.current?.imageInterpolation = .high; src.draw(in: rr); NSGraphicsContext.restoreGraphicsState()
}
save(icon, "app_icon")
print("ok")
