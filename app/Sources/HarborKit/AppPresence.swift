import Foundation

/// What the rule below needs to know about a window, so it can be tested without AppKit.
public struct WindowPresence: Equatable, Sendable {
    /// Has a title bar: a real window, not a menu bar popover, a status item or a tooltip.
    public var isTitled: Bool
    /// A panel, such as the menu bar popover.
    public var isPanel: Bool
    public var isVisible: Bool
    /// Minimized into the Dock.
    public var isMiniaturized: Bool

    public init(isTitled: Bool, isPanel: Bool = false, isVisible: Bool, isMiniaturized: Bool = false) {
        self.isTitled = isTitled
        self.isPanel = isPanel
        self.isVisible = isVisible
        self.isMiniaturized = isMiniaturized
    }
}

/// When Snug Harbor is in the Dock and the Cmd-Tab switcher, and when it is only the menu bar icon.
///
/// The menu bar icon is there as long as the app runs. The Dock icon and the Cmd-Tab entry are there only while a real
/// window is open, so closing the window leaves the icon in the menu bar and nothing else.
public enum AppPresence {
    /// Whether the app belongs in the Dock: some real window is on screen, or minimized (it would vanish from the Dock
    /// if the app dropped out of it).
    public static func showsInDock(_ windows: [WindowPresence]) -> Bool {
        windows.contains { $0.isTitled && !$0.isPanel && ($0.isVisible || $0.isMiniaturized) }
    }
}
