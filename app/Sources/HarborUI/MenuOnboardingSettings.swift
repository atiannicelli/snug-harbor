import HarborAPI
import HarborKit
import SwiftUI

/// The menu bar window: health at a glance, what's downloading, and the sharing switch.
public struct MenuBarContent: View {
    var env: AppEnvironment
    var openMain: (Screen) -> Void
    private var store: HarborStore { env.store }

    public init(env: AppEnvironment, openMain: @escaping (Screen) -> Void) {
        self.env = env
        self.openMain = openMain
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                HarborMarkView(health: store.health, height: 24).foregroundStyle(.tint)
                VStack(alignment: .leading, spacing: 1) {
                    Text("Snug Harbor").font(.headline)
                    Text(store.healthSummary).font(.callout).foregroundStyle(.secondary)
                }
                Spacer()
            }
            if case .unreachable = store.connection {
                Text("Open Snug Harbor to start it again.").font(.callout).foregroundStyle(.secondary)
            } else {
                if let connectivity = store.connectivity {
                    HStack(spacing: 6) {
                        StatusDot(color: connectivity.state == .online ? .green : .red)
                        Text("Internet: \(Format.connectivity(connectivity.state))")
                    }
                    .font(.callout)
                }
                if let lan = store.lan {
                    Toggle(isOn: Binding(get: { lan.sharing }, set: { on in Task { await store.setSharing(on) } })) {
                        VStack(alignment: .leading, spacing: 1) {
                            Text("Share on local network")
                            if lan.sharing, let address = ShareAddresses(lan).bonjour {
                                Text(address).font(.caption.monospaced()).foregroundStyle(.secondary)
                            }
                        }
                    }
                    .toggleStyle(.switch)
                }
                if !store.runningJobs.isEmpty {
                    Divider()
                    ForEach(store.runningJobs.prefix(3)) { job in
                        VStack(alignment: .leading, spacing: 3) {
                            HStack {
                                Text(job.title).lineLimit(1)
                                Spacer()
                                if let fraction = job.progress.fraction { Text(Format.percent(fraction)).monospacedDigit() }
                            }
                            .font(.callout)
                            ProgressView(value: job.progress.fraction ?? 0).controlSize(.small)
                        }
                    }
                    if store.queuedJobs.count > 0 {
                        Text("\(store.queuedJobs.count) more waiting").font(.caption).foregroundStyle(.secondary)
                    }
                }
                let alerts = store.alerts.filter { $0.severity != .info }
                if !alerts.isEmpty {
                    Divider()
                    ForEach(alerts.prefix(3)) { alert in
                        Label(alert.title, systemImage: alert.severity.symbol)
                            .foregroundStyle(alert.severity.color)
                            .font(.callout)
                            .lineLimit(1)
                    }
                }
            }
            Divider()
            HStack {
                Button("Open Snug Harbor") { openMain(.status) }
                    .keyboardShortcut("o")
                Spacer()
                Button("Quit") { NSApplication.shared.terminate(nil) }
                    .keyboardShortcut("q")
            }
        }
        .padding(14)
        .frame(width: 320)
    }
}

/// First run: background service, drives, the server-seaworthy checklist, a loadout, and its stow plan.
public struct OnboardingView: View {
    @Bindable var model: OnboardingModel
    var onFinish: () -> Void

    public init(model: OnboardingModel, onFinish: @escaping () -> Void) {
        self.model = model
        self.onFinish = onFinish
    }

    public var body: some View {
        HStack(spacing: 0) {
            steps
            Divider()
            VStack(spacing: 0) {
                ScrollView {
                    content
                        .padding(28)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                Divider()
                footer
            }
        }
        .frame(minWidth: 860, minHeight: 620)
    }

    private var steps: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(OnboardingModel.Step.allCases, id: \.self) { step in
                HStack {
                    Image(systemName: step < model.step ? "checkmark.circle.fill" : step == model.step ? "circle.inset.filled" : "circle")
                        .foregroundStyle(step <= model.step ? Color.accentColor : .secondary)
                    Text(step.title).foregroundStyle(step == model.step ? .primary : .secondary)
                }
            }
            Spacer()
        }
        .padding(20)
        .frame(width: 200)
        .background(.quaternary.opacity(0.3))
    }

    @ViewBuilder
    private var content: some View {
        switch model.step {
        case .welcome: welcome
        case .daemon: daemon
        case .drives: drives
        case .checklist: checklist
        case .loadout: loadout
        case .stowPlan: stowPlan
        case .done: done
        }
    }

    private var welcome: some View {
        VStack(alignment: .leading, spacing: 14) {
            // The icon image has a transparent margin around its tile; trim it so the tile lines up with the text.
            Image(nsImage: NSApplication.shared.applicationIconImage)
                .resizable()
                .frame(width: 80, height: 80)
                .padding(-8)
                .accessibilityHidden(true)
            Text("Welcome to Snug Harbor").font(.largeTitle.bold())
            Text("Snug Harbor keeps local copies of open resources (encyclopedias, medical references, maps, books, courses and an AI model) and refreshes them on a schedule, so they keep working when the internet doesn't.")
            Text("This Mac becomes a small server. Over the next few steps you'll let Snug Harbor run in the background, choose a drive, get the Mac ready to run unattended, and pick what to stow. You'll see exactly how much space it needs before anything downloads.")
                .foregroundStyle(.secondary)
        }
    }

    private var daemon: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Background service").font(.title.bold())
            Text("harbord does the downloading and serving. It runs at boot, before anyone logs in, so your stores stay available after a power cut.")
            GroupBox {
                HStack {
                    Image(systemName: daemonHealthy ? "checkmark.circle.fill" : "exclamationmark.circle")
                        .foregroundStyle(daemonHealthy ? .green : .orange)
                    Text(daemonText)
                    Spacer()
                    if let progress = model.daemon.progress {
                        ProgressView().controlSize(.small)
                        Text(progress).foregroundStyle(.secondary)
                    } else {
                        daemonAction
                    }
                }
                .padding(6)
            }
            if let error = model.daemon.error { Text(error).foregroundStyle(.red) }
            if model.daemon.status == .enabled, model.store.connection != .connected {
                if let stall = model.daemon.stall {
                    DaemonStallNotice(stall: stall)
                } else {
                    HStack { ProgressView().controlSize(.small); Text("Waiting for harbord to answer…") }
                }
            }
        }
        .task(id: model.daemon.status) {
            if model.daemon.status == .requiresApproval { await model.finishDaemonInstall() }
        }
    }

    @ViewBuilder
    private var daemonAction: some View {
        switch model.daemon.status {
        case .enabled:
            EmptyView()
        case .requiresApproval:
            Button("Open Login Items…") { model.daemon.openLoginItemsSettings() }
        case .notRegistered, .notFound:
            if model.daemon.bundleProblem == nil {
                Button("Install") { Task { await model.installDaemon() } }.buttonStyle(.borderedProminent)
            }
        }
    }

    private var daemonHealthy: Bool { model.daemon.status == .enabled && model.daemon.stall == nil }

    private var daemonText: String {
        switch model.daemon.status {
        case .enabled:
            if model.store.connection == .connected { "harbord is installed and running." }
            else if model.daemon.stall == nil { "harbord is installed and starting." }
            else { "harbord is installed but isn't answering." }
        case .requiresApproval: "Allow Snug Harbor in System Settings › General › Login Items & Extensions."
        case .notRegistered, .notFound: model.daemon.bundleProblem?.message ?? "harbord isn't installed yet."
        }
    }

    private var drives: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Choose a drive").font(.title.bold())
            Text("Snug Harbor needs a lot of space. An external APFS drive of 4 TB or more is best; the internal drive works for smaller loadouts. AI models stay on the internal drive because it's fastest.")
            ForEach(model.store.docks) { dock in
                DockCard(dock: dock, usage: model.store.storage?.docks.first { $0.dockId == dock.id }, store: model.store)
            }
        }
    }

    private var checklist: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("Get this Mac ready").font(.title.bold())
                Spacer()
                Button("Check again") { Task { await model.runChecks() } }.disabled(model.checking)
            }
            Text("A server should come back on its own after a power cut and keep running with no one logged in. Fix what you can now; you can come back to the rest later in Seaworthy check.")
                .foregroundStyle(.secondary)
            if model.checking { ProgressView("Checking…") }
            ForEach(model.checklist) { item in
                HStack(alignment: .top, spacing: 10) {
                    Image(systemName: item.result.symbol).foregroundStyle(item.result.color).font(.title3)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(item.title).font(.headline)
                        if let detail = item.detail { Text(detail).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
                        if case .manual(let command) = item.fix {
                            Text(command).font(.caption.monospaced()).textSelection(.enabled).foregroundStyle(.secondary)
                        }
                        if case .automatic(_, let command?) = item.fix {
                            Text("Or in Terminal: \(command)").font(.caption.monospaced()).textSelection(.enabled).foregroundStyle(.secondary)
                        }
                        if case .confirmFixedAddress(let instructions?) = item.fix {
                            Text(instructions).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    Spacer()
                    if let fix = item.fix { fixButton(item, fix) }
                }
                .padding(10)
                .background(.quaternary.opacity(0.3), in: RoundedRectangle(cornerRadius: 8))
            }
            if let error = model.fixError { Text(error).foregroundStyle(.orange) }
        }
    }

    @ViewBuilder
    private func fixButton(_ item: OnboardingModel.ChecklistItem, _ fix: OnboardingModel.ChecklistItem.Fix) -> some View {
        let busy = model.fixing == item.id
        switch fix {
        case .automatic:
            Button(busy ? "Fixing…" : "Fix") { Task { await model.applyFix(item) } }.disabled(busy)
        case .backgroundItem:
            Button(model.daemon.progress ?? (model.daemon.status == .requiresApproval ? "Open Login Items…" : "Install")) {
                Task { await model.applyFix(item) }
            }
            .disabled(model.daemon.progress != nil)
        case .confirmFixedAddress:
            Button(busy ? "Confirming…" : "I've reserved it") { Task { await model.applyFix(item) } }.disabled(busy)
        case .markHomeNetwork:
            Button(busy ? "Saving…" : "This is my home network") { Task { await model.applyFix(item) } }.disabled(busy)
        case .manual:
            EmptyView()
        }
    }

    private var loadout: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Pick a loadout").font(.title.bold())
            Text("Each loadout is a set of items sized for a drive. You can add or remove items later from the manifest.")
                .foregroundStyle(.secondary)
            Picker("Drive", selection: $model.loadoutDockId) {
                ForEach(model.store.docks.filter(\.adopted)) { dock in
                    Text("\(dock.name) · \(Format.bytes(dock.freeBytes)) free").tag(Optional(dock.id))
                }
            }
            .fixedSize()
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 250), spacing: 12)], spacing: 12) {
                ForEach(model.manifest.loadouts) { loadout in
                    LoadoutCard(
                        loadout: loadout,
                        recommended: loadout.id == model.recommendedLoadoutId,
                        selected: loadout.id == model.selectedLoadoutId,
                        action: { model.selectedLoadoutId = loadout.id },
                        actionTitle: loadout.id == model.selectedLoadoutId ? "Selected" : "Choose"
                    )
                }
            }
            if model.loadoutNeedsRegion {
                VStack(alignment: .leading) {
                    Text("Maps region").font(.headline)
                    if let region = model.region {
                        HStack {
                            Text(region.name)
                            Button("Change") { model.region = nil }
                        }
                    } else {
                        RegionPicker(manifest: model.manifest) { model.region = $0 }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var stowPlan: some View {
        if let stowPlan = model.stowPlan {
            StowPlanSheet(model: stowPlan) { model.back() }
                .frame(minHeight: 520)
        } else {
            ProgressView("Working out the stow plan…")
        }
    }

    private var done: some View {
        VStack(alignment: .leading, spacing: 14) {
            Image(systemName: "checkmark.seal.fill").font(.system(size: 48)).foregroundStyle(.green)
            Text("Snug Harbor is stowing up").font(.largeTitle.bold())
            Text("Downloads run in the background and keep going after you close this window. Snug Harbor lives in the menu bar.")
            Text("When the internet goes down, turn on sharing from the menu bar (or, on your home network, let Snug Harbor do it for you) and open harbor.local on any device on your network.")
                .foregroundStyle(.secondary)
        }
    }

    private var footer: some View {
        HStack {
            if model.step != .welcome && model.step != .done {
                Button("Back") { model.back() }
            }
            Spacer()
            switch model.step {
            case .loadout:
                Button("Skip for now") { Task { await model.skipLoadout() } }
                Button("Review stow plan") { Task { await model.next() } }
                    .buttonStyle(.borderedProminent).disabled(!model.canContinue)
            case .stowPlan:
                EmptyView()
            case .done:
                Button("Finish", action: onFinish).buttonStyle(.borderedProminent)
            default:
                Button("Continue") { Task { await model.next() } }
                    .buttonStyle(.borderedProminent).disabled(!model.canContinue)
            }
        }
        .padding(16)
        .onChange(of: model.stowPlan?.phase) { _, phase in
            if phase == .applied { Task { await model.next() } }
        }
    }
}
