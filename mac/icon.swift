import AppKit
let output = URL(fileURLWithPath: CommandLine.arguments[1])
let icon = NSImage(contentsOfFile: "web/logo.svg")!
for points in [16,32,128,256,512] {
    for multiplier in [1,2] {
        let pixels = points * multiplier
        let bitmap = NSBitmapImageRep(bitmapDataPlanes:nil,pixelsWide:pixels,pixelsHigh:pixels,bitsPerSample:8,samplesPerPixel:4,hasAlpha:true,isPlanar:false,colorSpaceName:.deviceRGB,bytesPerRow:0,bitsPerPixel:0)!
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep:bitmap)
        let side = CGFloat(pixels)
        icon.draw(in: NSRect(x: side*0.08,y: side*0.08,width: side*0.84,height: side*0.84))
        NSGraphicsContext.restoreGraphicsState()
        let name = "icon_\(points)x\(points)" + (multiplier == 2 ? "@2x" : "") + ".png"
        try bitmap.representation(using:.png,properties:[:])!.write(to:output.appendingPathComponent(name))
    }
}
