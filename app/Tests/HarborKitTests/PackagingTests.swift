import Foundation
import Testing

/// What the shipped app bundle declares about itself. These can't be seen from the Swift code, and getting one wrong
/// quietly changes how the app behaves on a Mac: whether it is in the Dock and Cmd-Tab, and whether Spotlight finds it.
@Suite struct PackagingTests {
    private static let root = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent() // HarborKitTests
        .deletingLastPathComponent() // Tests
        .deletingLastPathComponent() // app
        .deletingLastPathComponent() // the repository

    private static func infoPlist() throws -> [String: Any] {
        let url = root.appendingPathComponent("packaging/macos/Info.plist")
        let data = try Data(contentsOf: url)
        return try #require(try PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any])
    }

    @Test func theAppShowsInTheDockAndCmdTab() throws {
        // LSUIElement makes an "agent" app for good: no Dock icon, no Cmd-Tab entry, and a Spotlight launch that opens
        // nothing visible. The app leaves the Dock when its last window closes by switching its activation policy
        // (AppPresence), which a plist key can't do. The menu bar icon is a MenuBarExtra and doesn't need either.
        let plist = try Self.infoPlist()
        #expect(plist["LSUIElement"] == nil, "LSUIElement hides the app from the Dock and Cmd-Tab")
        #expect(plist["LSBackgroundOnly"] == nil)
    }

    @Test func spotlightFindsItByItsName() throws {
        let plist = try Self.infoPlist()
        #expect(plist["CFBundleDisplayName"] as? String == "Snug Harbor")
        #expect(plist["CFBundleName"] as? String == "Snug Harbor")
        #expect(plist["CFBundlePackageType"] as? String == "APPL")
        #expect(plist["CFBundleIdentifier"] as? String == "io.github.atiannicelli.snug-harbor")
    }

    @Test func theIconHasEverySizeTheDockUses() throws {
        let plist = try Self.infoPlist()
        #expect(plist["CFBundleIconFile"] as? String == "AppIcon")
        let iconset = Self.root.appendingPathComponent("packaging/macos/AppIcon.iconset")
        for size in ["16x16", "32x32", "128x128", "256x256", "512x512"] {
            for scale in ["", "@2x"] {
                let name = "icon_\(size)\(scale).png"
                #expect(FileManager.default.fileExists(atPath: iconset.appendingPathComponent(name).path), "\(name) is missing")
            }
        }
    }
}
