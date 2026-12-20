import AppKit
import HarborAPI
import HarborKit
import HarborUI
import Sparkle
import SwiftUI

@main
struct SnugHarborApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        MenuBarExtra {
            MenuBarContent(env: delegate.env) { screen in delegate.showMain(screen) }
        } label: {
            MenuBarLabel(store: delegate.env.store)
        }
        .menuBarExtraStyle(.window)
        .commands {
            // The app is in the Dock, so it has a menu bar of its own. There is no Settings window: the settings sit on
            // the pages they belong to, so About, updates and the notices live here, where Mac apps keep them.
            CommandGroup(replacing: .appInfo) {
                Button("About Snug Harbor") { AboutPanel.show() }
                Button("Third-Party Notices…") { ThirdPartyNotices.show() }
                Button("Check for Updates…") { delegate.env.updater.checkForUpdates() }
                    .disabled(!delegate.env.updater.canCheckForUpdates)
            }
            // Status holds the most that was in Settings: the background service, this Mac and updates.
            CommandGroup(replacing: .appSettings) {
                Button("Settings…") { delegate.showMain(.status) }
                    .keyboardShortcut(",", modifiers: .command)
            }
        }
    }
}

private struct MenuBarLabel: View {
    var store: HarborStore

    var body: some View {
        Image(nsImage: HarborMark.image(badge: store.health.markBadge))
            .accessibilityLabel("Snug Harbor: \(store.healthSummary)")
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    let env: AppEnvironment
    private var mainWindow: NSWindow?
    private var onboardingWindow: NSWindow?

    override init() {
        let inBundle = Bundle.main.bundleURL.pathExtension == "app"
        let developing = ProcessInfo.processInfo.environment["HARBOR_ADMIN_SOCKET"] != nil
        let real = inBundle && !developing
        env = AppEnvironment(
            api: AdminAPI.client(),
            daemonService: real ? LaunchDaemonService() : FakeDaemonService(status: .enabled),
            helperService: real ? LaunchDaemonService(plistName: LaunchDaemonService.helperPlistName) : FakeDaemonService(status: .enabled),
            helper: real ? XPCPrivilegedHelper() : FakePrivilegedHelper(),
            updater: SparkleUpdater.make() ?? NoUpdater(),
            bundleProblem: real ? DaemonBundle(url: Bundle.main.bundleURL).problem : nil,
            jobProbe: real ? LaunchctlProbe() : FakeDaemonJobProbe()
        )
        super.init()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        observeOnboarding()
        // Open the window so a launch from Spotlight, the Dock or Finder shows something. If setup turns out to be
        // needed it opens over this and hides it. A login item starts quietly, with only the menu bar icon.
        if !Self.launchedAsLoginItem { showMain(env.screen) }
        Task { await env.start() }
    }

    /// Closing the window leaves Snug Harbor running, as it always has: harbord and the menu bar icon don't depend on it.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    /// A click on the Dock icon, or opening the app again, brings the window back when it was closed or hidden.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        if !hasVisibleWindows { showMain(env.screen) }
        return true
    }

    /// Whether macOS started the app at login (a Login Items entry), as opposed to the user opening it.
    private static var launchedAsLoginItem: Bool {
        guard let event = NSAppleEventManager.shared().currentAppleEvent,
              event.eventID == AEEventID(kAEOpenApplication)
        else { return false }
        return event.paramDescriptor(forKeyword: AEKeyword(keyAEPropData))?.enumCodeValue == OSType(keyAELaunchedAsLogInItem)
    }

    func showMain(_ screen: Screen) {
        env.screen = screen
        let window = mainWindow ?? makeWindow(title: "Snug Harbor", size: NSSize(width: 1040, height: 720)) {
            MainWindow(env: self.env)
        }
        mainWindow = window
        present(window)
    }

    func showOnboarding() {
        let window = onboardingWindow ?? makeWindow(title: "Set up Snug Harbor", size: NSSize(width: 900, height: 660)) {
            OnboardingView(model: self.env.onboarding) { [weak self] in
                self?.env.showOnboarding = false
                self?.onboardingWindow?.close()
                self?.showMain(.status)
            }
        }
        if onboardingWindow == nil {
            // Closing setup early must let "Run setup again…" open it later.
            NotificationCenter.default.addObserver(forName: NSWindow.willCloseNotification, object: window, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.env.showOnboarding = false }
            }
        }
        onboardingWindow = window
        // Setup is the first thing to see: hide the main window, which setup reopens when it finishes.
        mainWindow?.orderOut(nil)
        present(window)
    }

    private func observeOnboarding() {
        withObservationTracking {
            _ = env.showOnboarding
        } onChange: { [weak self] in
            Task { @MainActor in
                guard let self else { return }
                if self.env.showOnboarding { self.showOnboarding() }
                self.observeOnboarding()
            }
        }
    }

    private func makeWindow<Content: View>(
        title: String, size: NSSize,
        style: NSWindow.StyleMask = [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
        @ViewBuilder content: () -> Content
    ) -> NSWindow {
        let window = NSWindow(
            contentRect: NSRect(origin: .zero, size: size),
            styleMask: style,
            backing: .buffered,
            defer: false
        )
        window.title = title
        window.isReleasedWhenClosed = false
        window.contentViewController = NSHostingController(rootView: content())
        window.setContentSize(size)
        window.center()
        return window
    }

    private func present(_ window: NSWindow) {
        // A minimized window isn't visible, so a Dock click would otherwise order it front but leave it in the Dock.
        if window.isMiniaturized { window.deminiaturize(nil) }
        NSApp.activate()
        window.makeKeyAndOrderFront(nil)
    }
}

/// Sparkle's standard updater, only when the app is bundled with a feed URL and public key.
@MainActor
final class SparkleUpdater: AppUpdater {
    private let controller: SPUStandardUpdaterController

    private init() {
        controller = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: nil, userDriverDelegate: nil)
    }

    static func make() -> SparkleUpdater? {
        let info = Bundle.main.infoDictionary ?? [:]
        guard Bundle.main.bundleURL.pathExtension == "app",
              let feed = info["SUFeedURL"] as? String, !feed.isEmpty,
              let key = info["SUPublicEDKey"] as? String, !key.isEmpty
        else { return nil }
        return SparkleUpdater()
    }

    var canCheckForUpdates: Bool { controller.updater.canCheckForUpdates }

    var automaticallyChecksForUpdates: Bool {
        get { controller.updater.automaticallyChecksForUpdates }
        set { controller.updater.automaticallyChecksForUpdates = newValue }
    }

    func checkForUpdates() {
        controller.checkForUpdates(nil)
    }
}
