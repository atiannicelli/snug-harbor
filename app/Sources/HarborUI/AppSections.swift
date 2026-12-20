import AppKit
import HarborAPI
import HarborKit
import SwiftUI

// What used to live in the Settings window's General, Updates and About tabs, now on the Status page, in the app menu
// and on the "can't reach harbord" screen.

/// harbord, the background service: whether it's installed and answering, and the actions that fix it.
struct BackgroundServiceView: View {
    var env: AppEnvironment

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Background service").font(.headline)
            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                row("harbord", daemonText)
                if let system = env.store.system {
                    row("Version", system.version)
                    row("Running since", Format.relative(system.startedAt))
                }
            }
            HStack {
                if let progress = env.daemon.progress {
                    ProgressView().controlSize(.small)
                    Text(progress).foregroundStyle(.secondary)
                } else {
                    actions
                }
            }
            .controlSize(.small)
            if env.daemon.status != .enabled, let problem = env.daemon.bundleProblem {
                Text(problem.message).foregroundStyle(.secondary)
            }
            if env.daemon.status == .enabled, env.store.connection != .connected, let stall = env.daemon.stall {
                DaemonStallNotice(stall: stall)
            }
            if let error = env.daemon.error { Text(error).foregroundStyle(.red) }
        }
        .task(id: env.daemon.status) {
            guard env.daemon.status == .requiresApproval else { return }
            await env.daemon.finishAfterApproval(appVersion: env.appVersion)
            if env.daemon.status == .enabled { await env.store.refresh() }
        }
    }

    private func row(_ label: String, _ value: String) -> some View {
        GridRow {
            Text(label).foregroundStyle(.secondary)
            Text(value)
        }
    }

    @ViewBuilder
    private var actions: some View {
        switch env.daemon.status {
        case .enabled:
            Button("Restart") { Task { await env.store.restartDaemon() } }
            Button("Uninstall…", role: .destructive) { Task { await env.daemon.uninstall() } }
        case .requiresApproval:
            Button("Open Login Items…") { env.daemon.openLoginItemsSettings() }
        case .notRegistered, .notFound:
            if env.daemon.bundleProblem == nil {
                Button("Install") { Task { await env.daemon.install(appVersion: env.appVersion) } }
            }
        }
    }

    private var daemonText: String {
        switch env.daemon.status {
        case .enabled: env.store.connection == .connected ? "Running" : "Installed, not answering"
        case .requiresApproval: "Waiting for approval"
        case .notRegistered, .notFound: env.daemon.bundleProblem == nil ? "Not installed" : "Can't install from this copy"
        }
    }
}

/// The Mac harbord runs on, and a way back into setup.
struct ThisMacView: View {
    var env: AppEnvironment

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("This Mac").font(.headline)
            if let host = env.store.system?.host {
                Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                    GridRow { Text("Model").foregroundStyle(.secondary); Text("\(host.model), \(host.chip)") }
                    GridRow { Text("Memory").foregroundStyle(.secondary); Text(Format.bytes(host.memoryBytes)) }
                    GridRow { Text("Network name").foregroundStyle(.secondary); Text("\(host.localHostname).local") }
                }
            }
            Button("Run setup again…") { env.showOnboarding = true }.controlSize(.small)
        }
    }
}

/// The app's version and whether it looks for updates by itself.
struct UpdatesView: View {
    var env: AppEnvironment

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Updates").font(.headline)
            Text("Snug Harbor \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "Development build")")
            Toggle("Check for updates automatically", isOn: Binding(
                get: { env.updater.automaticallyChecksForUpdates },
                set: { env.updater.automaticallyChecksForUpdates = $0 }
            ))
            .disabled(!env.updater.canCheckForUpdates)
            Button("Check for updates now") { env.updater.checkForUpdates() }
                .controlSize(.small)
                .disabled(!env.updater.canCheckForUpdates)
            Text("Updates are signed and checked before they install. After an update, harbord restarts on the new version.")
                .font(.caption).foregroundStyle(.secondary)
        }
    }
}

/// The manifest's version and when it was last checked, with a button to check now. In the Manifest page's toolbar.
struct ManifestInfoView: View {
    var env: AppEnvironment

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("The manifest").font(.headline)
            if let info = env.store.manifestInfo {
                Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                    GridRow {
                        Text("Version").foregroundStyle(.secondary)
                        Text(info.version == "00000000T000000Z" ? "None loaded yet" : info.version)
                    }
                    GridRow { Text("Items").foregroundStyle(.secondary); Text("\(info.itemCount) items, \(info.loadoutCount) loadouts") }
                    if let last = info.lastSyncAt {
                        GridRow { Text("Last checked").foregroundStyle(.secondary); Text(Format.relative(last)) }
                    }
                    if let next = info.nextSyncAt {
                        GridRow { Text("Next check").foregroundStyle(.secondary); Text(Format.relative(next)) }
                    }
                }
                if let error = info.lastSyncError {
                    Text(error.detail ?? error.title).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
                }
            }
            Button("Check for manifest updates") { Task { await env.store.syncManifest() } }
        }
        .padding(16)
        .frame(width: 320, alignment: .leading)
    }
}

/// The standard About panel, with the licence and the acknowledgement that used to be on the Settings window's About tab.
@MainActor
public enum AboutPanel {
    public static func show() {
        let text = "Licensed under the Apache License 2.0.\n\nSnug Harbor is built on open source software. The content it stows comes from open publishers under their own licences, listed in the manifest and on the portal's Sources page. The licences of the software inside the app are under Third-Party Notices."
        let credits = NSAttributedString(string: text, attributes: [
            .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize),
            .foregroundColor: NSColor.labelColor,
        ])
        NSApp.activate()
        NSApp.orderFrontStandardAboutPanel(options: [.credits: credits])
    }
}
