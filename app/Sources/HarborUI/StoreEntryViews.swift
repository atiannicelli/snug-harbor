import HarborAPI
import HarborKit
import SwiftUI

// What the Stores page showed for each stowed item. It now lives on the item's card in the Manifest.

/// A store entry's state at a glance: where it is and how fresh, its schedule, and any job or error.
struct StoreEntryStatus: View {
    var store: HarborStore
    var entry: Schemas.StoreEntry
    /// Name the entry, for an item that has several (a map of two regions).
    var named = false

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            // Each fact is ordinary text that wraps between words. Rows of several small views squeeze each other
            // character by character in a narrow card.
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                StatusDot(color: entry.stateColor)
                Text(headline).fixedSize(horizontal: false, vertical: true)
                if entry.retired { FitBadge(label: "Retired", color: .orange) }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            Label(Format.schedule(entry.schedule), systemImage: entry.schedule.paused ? "pause.circle" : "calendar")
                .font(.caption2)
                .foregroundStyle(.tertiary)
                .fixedSize(horizontal: false, vertical: true)
            if let freshness {
                Text(freshness).font(.caption2).foregroundStyle(.tertiary).fixedSize(horizontal: false, vertical: true)
            }
            if let job = store.job(for: entry), job.state == .running {
                ProgressView(value: job.progress.fraction ?? 0).frame(maxWidth: 320)
            }
            if entry.state == .failed, let error = entry.lastError {
                Text(error.detail ?? error.title).font(.caption).foregroundStyle(.red).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    /// "Ready · 12.4 · on Stores", with the entry's name first when its item has several.
    private var headline: String {
        var parts: [String] = []
        if named { parts.append("\(entry.label ?? entry.title) (\(entry.variant))") }
        parts.append(Format.storeState(entry))
        if let version = entry.version { parts.append(version) }
        if let dock = store.dock(id: entry.dockId)?.name { parts.append("on \(dock)") }
        return parts.joined(separator: " · ")
    }

    /// "Resupplied 3 weeks ago · Next check in 1 hour", or nil when neither is known.
    private var freshness: String? {
        var parts: [String] = []
        if let last = entry.lastResuppliedAt { parts.append("Resupplied \(Format.relative(last))") }
        if let next = entry.nextCheckAt, !entry.schedule.paused { parts.append("Next check \(Format.relative(next))") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}

/// The actions on stowed items: resupply, schedule, variant, move, open and remove. One menu for the item; an item
/// with several entries gets a submenu for each.
struct StoreEntryMenu: View {
    var env: AppEnvironment
    var item: Schemas.SupplySummary
    var entries: [Schemas.StoreEntry]
    var onEditSchedule: (Schemas.StoreEntry) -> Void
    private var store: HarborStore { env.store }

    var body: some View {
        Menu {
            if entries.count == 1, let entry = entries.first {
                actions(for: entry)
            } else {
                ForEach(entries) { entry in
                    Menu(entry.label ?? entry.title) { actions(for: entry) }
                }
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help("Resupply, schedule, move or remove")
    }

    @ViewBuilder
    private func actions(for entry: Schemas.StoreEntry) -> some View {
        Button("Resupply now") { Task { await store.resupplyNow(entry) } }
            .disabled(entry.currentJobId != nil || entry.state == .removing)
        Button("Edit schedule…") { onEditSchedule(entry) }
        Button(entry.schedule.paused ? "Resume schedule" : "Pause schedule") {
            Task { await store.setPaused(entry, !entry.schedule.paused) }
        }
        if item.variants.count > 1 {
            Menu("Change variant") {
                ForEach(item.variants.filter { $0.id != entry.variant }) { variant in
                    Button("\(variant.title) · \(Format.bytes(variant.approxBytes))") {
                        env.review(ManifestModel.variantRequest(entry, variant: variant.id))
                    }
                }
            }
        }
        let others = store.docks.filter { $0.adopted && $0.id != entry.dockId }
        if !others.isEmpty {
            Menu("Move to") {
                ForEach(others) { dock in
                    Button(dock.name) { env.review(ManifestModel.moveRequest(entry, to: dock.id)) }
                }
            }
        }
        if entry.state == .ready, let path = entry.portalPath, let base = store.lan?.urls.first, let url = URL(string: base + path) {
            Link("Open in browser", destination: url)
        }
        Divider()
        Button("Remove…", role: .destructive) { env.review(ManifestModel.removalRequest([entry])) }
    }
}
