import AppKit
// usage: text <out.png> <text> <fontName> <size> <kern> <r> <g> <b> <a> <width> <height> <glowRadius>
let a = CommandLine.arguments
let out = a[1], txt = a[2], fname = a[3]
let size = CGFloat(Double(a[4])!), kern = CGFloat(Double(a[5])!)
let col = NSColor(srgbRed: CGFloat(Double(a[6])!), green: CGFloat(Double(a[7])!), blue: CGFloat(Double(a[8])!), alpha: CGFloat(Double(a[9])!))
let W = Int(a[10])!, H = Int(a[11])!, glow = CGFloat(Double(a[12])!)
let font = NSFont(name: fname, size: size)!
let shadow = NSShadow(); shadow.shadowBlurRadius = glow; shadow.shadowOffset = .zero
shadow.shadowColor = NSColor(srgbRed: 0.85, green: 0.12, blue: 0.22, alpha: glow > 0 ? 0.9 : 0)
let attrs: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: col, .kern: kern, .shadow: shadow]
let s = NSAttributedString(string: txt, attributes: attrs)
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: W, pixelsHigh: H, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
let b = s.size()
// trailing kern adds space after last glyph; compensate
s.draw(at: NSPoint(x: (CGFloat(W) - b.width + kern) / 2, y: (CGFloat(H) - b.height) / 2))
NSGraphicsContext.restoreGraphicsState()
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: out))
