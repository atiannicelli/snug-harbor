import HarborAPI
import HarborKit
import SwiftUI

/// Edits one entry's resupply schedule; "Use manifest default" clears the user's override.
struct ScheduleEditor: View {
    enum Kind: String, CaseIterable, Identifiable {
        case onRelease, interval, manual
        var id: String { rawValue }
        var title: String {
            switch self {
            case .onRelease: "When a new version comes out"
            case .interval: "On a fixed schedule"
            case .manual: "Only when I ask"
            }
        }
    }

    static let checkPresets = ["PT6H", "P1D", "P7D"]
    static let everyPresets = ["P1D", "P7D", "P14D", "P1M", "P3M", "P6M"]

    var entry: Schemas.StoreEntry
    var onSave: (Schemas.CatalogSchedule?) -> Void
    var onCancel: () -> Void

    @State private var kind: Kind
    @State private var checkEvery: String
    @State private var every: String
    @State private var useWindow: Bool
    @State private var windowStart: String
    @State private var windowEnd: String

    init(entry: Schemas.StoreEntry, onSave: @escaping (Schemas.CatalogSchedule?) -> Void, onCancel: @escaping () -> Void) {
        self.entry = entry
        self.onSave = onSave
        self.onCancel = onCancel
        let schedule = entry.schedule
        let kind: Kind = switch schedule.kind {
        case .onRelease: .onRelease
        case .interval: .interval
        case .manual: .manual
        }
        _kind = State(initialValue: kind)
        _checkEvery = State(initialValue: schedule.checkEvery ?? "P1D")
        _every = State(initialValue: schedule.every ?? "P1M")
        _useWindow = State(initialValue: schedule.window != nil)
        _windowStart = State(initialValue: schedule.window?.start ?? "01:00")
        _windowEnd = State(initialValue: schedule.window?.end ?? "06:00")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text("Snug Harbor schedule for \(entry.title)").font(.headline)
            Text(entry.schedule.source == .manifest ? "Using the manifest's default." : "You changed this from the manifest's default.")
                .font(.caption).foregroundStyle(.secondary)
            Picker("Resupply", selection: $kind) {
                ForEach(Kind.allCases) { Text($0.title).tag($0) }
            }
            .pickerStyle(.radioGroup)
            switch kind {
            case .onRelease:
                Picker("Check for new versions", selection: $checkEvery) {
                    ForEach(Self.options(Self.checkPresets, current: checkEvery), id: \.self) { Text(ISODuration.everyPhrase($0)).tag($0) }
                }
            case .interval:
                Picker("Download a fresh copy", selection: $every) {
                    ForEach(Self.options(Self.everyPresets, current: every), id: \.self) { Text(ISODuration.everyPhrase($0)).tag($0) }
                }
            case .manual:
                Text("Snug Harbor only runs when you choose Resupply now.").foregroundStyle(.secondary)
            }
            if kind != .manual {
                Toggle("Only download between", isOn: $useWindow)
                if useWindow {
                    HStack {
                        TextField("Start", text: $windowStart).frame(width: 70)
                        Text("and")
                        TextField("End", text: $windowEnd).frame(width: 70)
                        Text("(24-hour, local time)").foregroundStyle(.secondary)
                    }
                    .textFieldStyle(.roundedBorder)
                }
            }
            HStack {
                Button("Use manifest default") { onSave(nil) }
                    .disabled(entry.schedule.source == .manifest)
                Spacer()
                Button("Cancel", action: onCancel).keyboardShortcut(.cancelAction)
                Button("Save") { onSave(schedule) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(useWindow && !(Self.isTime(windowStart) && Self.isTime(windowEnd)))
            }
        }
        .padding(20)
        .frame(width: 460)
    }

    var schedule: Schemas.CatalogSchedule {
        let window = useWindow && kind != .manual ? Schemas.CatalogSchedule.WindowPayload(start: windowStart, end: windowEnd) : nil
        return switch kind {
        case .onRelease: .init(kind: .onRelease, checkEvery: checkEvery, window: window)
        case .interval: .init(kind: .interval, every: every, window: window)
        case .manual: .init(kind: .manual)
        }
    }

    static func options(_ presets: [String], current: String) -> [String] {
        presets.contains(current) ? presets : [current] + presets
    }

    static func isTime(_ text: String) -> Bool {
        let parts = text.split(separator: ":")
        guard parts.count == 2, let h = Int(parts[0]), let m = Int(parts[1]), parts[1].count == 2 else { return false }
        return (0..<24).contains(h) && (0..<60).contains(m)
    }
}
