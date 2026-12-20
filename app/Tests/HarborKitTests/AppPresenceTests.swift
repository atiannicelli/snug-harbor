import Foundation
import HarborKit
import Testing

@Suite struct AppPresenceTests {
    private let mainWindow = WindowPresence(isTitled: true, isVisible: true)
    private let closedWindow = WindowPresence(isTitled: true, isVisible: false)
    private let minimized = WindowPresence(isTitled: true, isVisible: false, isMiniaturized: true)
    /// The menu bar icon's popover is a panel without a title bar, and is on screen whenever it is open.
    private let popover = WindowPresence(isTitled: false, isPanel: true, isVisible: true)
    /// The status item itself is a window too, always on screen.
    private let statusItem = WindowPresence(isTitled: false, isVisible: true)

    @Test func anOpenWindowPutsTheAppInTheDock() {
        #expect(AppPresence.showsInDock([mainWindow]))
    }

    @Test func closingTheLastWindowLeavesOnlyTheMenuBarIcon() {
        #expect(!AppPresence.showsInDock([closedWindow]))
        #expect(!AppPresence.showsInDock([]))
    }

    @Test func theMenuBarIconAndItsPopoverDoNotCountAsAWindow() {
        // They are on screen the whole time the app runs, so counting them would keep the Dock icon forever.
        #expect(!AppPresence.showsInDock([statusItem]))
        #expect(!AppPresence.showsInDock([popover, statusItem, closedWindow]))
    }

    @Test func aMinimizedWindowKeepsTheAppInTheDock() {
        // Dropping out of the Dock would take the minimized window with it, with no way to bring it back.
        #expect(AppPresence.showsInDock([minimized]))
    }

    @Test func oneOpenWindowAmongClosedOnesIsEnough() {
        #expect(AppPresence.showsInDock([closedWindow, popover, mainWindow, statusItem]))
    }

    @Test func setupOrTheNoticesKeepTheAppInTheDockToo() {
        // Any real window counts, not just the main one: the app stays while setup is open with the main window hidden.
        let setup = WindowPresence(isTitled: true, isVisible: true)
        #expect(AppPresence.showsInDock([closedWindow, setup]))
    }
}
