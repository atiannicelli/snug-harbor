import AppKit
import HarborAPI
import HarborKit
import SwiftUI

extension Schemas.StowPlan.FitPayload {
    var color: Color {
        switch self {
        case .green: .green
        case .amber: .orange
        case .red: .red
        case .unknown: .secondary
        }
    }

    var label: String {
        switch self {
        case .green: "Fits"
        case .amber: "Tight"
        case .red: "Doesn't fit"
        case .unknown: "Working out…"
        }
    }
}

extension Schemas.FitStatus {
    var color: Color {
        switch self {
        case .green: .green
        case .amber: .orange
        case .red: .red
        }
    }

    var label: String {
        switch self {
        case .green: "Fits"
        case .amber: "Tight"
        case .red: "Doesn't fit"
        }
    }
}

struct FitBadge: View {
    var label: String
    var color: Color

    var body: some View {
        Text(label)
            .font(.caption.weight(.semibold))
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .foregroundStyle(color)
            .background(color.opacity(0.15), in: Capsule())
    }
}

struct StatusDot: View {
    var color: Color

    var body: some View {
        Circle().fill(color).frame(width: 8, height: 8)
    }
}

/// A labelled figure in a grid: "Download · 41.2 GB".
struct Figure: View {
    var title: String
    var value: String
    var detail: String?
    var emphasis: Color?

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            Text(value).font(.title3.monospacedDigit().weight(.medium)).foregroundStyle(emphasis ?? .primary)
            if let detail { Text(detail).font(.caption2).foregroundStyle(.secondary) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A horizontal bar split into labelled segments, scaled to `total`.
struct SegmentBar: View {
    struct Segment: Identifiable {
        var id: String { label }
        var label: String
        var bytes: Int64
        var color: Color
        var striped = false
        /// Drawn at `tallHeight`, so a part of the bar stands out from the rest.
        var isTall = false
    }

    /// Neighbouring segments of the same height, drawn as one block so its ends are rounded and its inside is not.
    private struct Run: Identifiable {
        var id: Int
        var isTall: Bool
        var segments: [Segment]
    }

    var segments: [Segment]
    var total: Int64
    /// The height of ordinary segments.
    var height: CGFloat = 14
    /// The height of tall segments; the same as `height` when nil.
    var tallHeight: CGFloat?

    private var runs: [Run] {
        var runs: [Run] = []
        for segment in segments where segment.bytes > 0 {
            if let last = runs.last, last.isTall == segment.isTall {
                runs[runs.count - 1].segments.append(segment)
            } else {
                runs.append(Run(id: runs.count, isTall: segment.isTall, segments: [segment]))
            }
        }
        return runs
    }

    /// Each segment's width (see `BarLayout`), by segment id.
    private func widths(in width: CGFloat) -> [String: CGFloat] {
        let visible = segments.filter { $0.bytes > 0 }
        let widths = BarLayout.widths(for: visible.map(\.bytes), total: total, available: Double(width))
        return Dictionary(uniqueKeysWithValues: zip(visible.map(\.id), widths.map { CGFloat($0) }))
    }

    var body: some View {
        let tall = max(tallHeight ?? height, height)
        GeometryReader { proxy in
            let widths = widths(in: proxy.size.width)
            HStack(alignment: .center, spacing: 1) {
                ForEach(runs) { run in
                    HStack(spacing: 1) {
                        ForEach(run.segments) { segment in
                            let width = widths[segment.id] ?? 2
                            Rectangle()
                                .fill(segment.color.opacity(segment.striped ? 0.45 : 1))
                                .overlay {
                                    if segment.striped {
                                        Stripes().stroke(segment.color, lineWidth: 1).clipped()
                                    }
                                }
                                .frame(width: width)
                                .help("\(segment.label): \(Format.bytes(segment.bytes))")
                        }
                    }
                    .frame(height: run.isTall ? tall : height)
                    .clipShape(RoundedRectangle(cornerRadius: run.isTall ? 6 : 3))
                }
                Spacer(minLength: 0)
            }
            .frame(maxHeight: .infinity, alignment: .center)
        }
        .frame(height: tall)
        // The empty track: the free space, at the ordinary height.
        .background(alignment: .center) {
            RoundedRectangle(cornerRadius: 3).fill(Color.secondary.opacity(0.12)).frame(height: height)
        }
    }
}

private struct Stripes: Shape {
    func path(in rect: CGRect) -> Path {
        var path = Path()
        var x = rect.minX - rect.height
        while x < rect.maxX {
            path.move(to: CGPoint(x: x, y: rect.maxY))
            path.addLine(to: CGPoint(x: x + rect.height, y: rect.minY))
            x += 5
        }
        return path
    }
}

/// The colour of each part of a drive's bar. The key under the bar uses the same function, so they can't drift apart.
/// A stowed type has the colour it has everywhere else in the app (`categoryColor`). Photos and media get colours no
/// type uses, so the two things that live outside the stowed items are easy to pick out.
func barColor(_ part: StorageBar.Part) -> Color {
    switch part {
    case .other: .gray
    case .photos: Color(red: 0.88, green: 0.32, blue: 0.52)
    case .media: Color(red: 0.36, green: 0.46, blue: 0.78)
    case .stowed(let category): categoryColor(category)
    case .stowedUnsorted: .blue
    case .extra: .purple
    case .free: Color.secondary.opacity(0.12)
    case .reserve: .orange
    }
}

/// Parts that are space set aside rather than data are striped, so they read differently from used space without colour.
func barStriped(_ part: StorageBar.Part) -> Bool {
    part == .extra || part == .reserve
}

/// One entry of the key under a drive's bar: the part's symbol and name in its colour, and how big it is.
struct StorageKeyItem: View {
    var part: StorageBar.Part
    var bytes: Int64

    /// The bar's colour, except for free space, whose colour in the bar is nearly invisible.
    private var color: Color { part == .free ? .secondary : barColor(part) }

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: part.symbol).foregroundStyle(color)
            // Mixed a little toward the text colour, so the paler hues (yellow, mint) stay readable as text.
            Text("\(part.label) · \(Format.bytes(bytes))").foregroundStyle(color.mix(with: .primary, by: 0.3))
        }
        .font(.caption)
        .help(part.explanation)
    }
}

/// Lays its children out in a row and wraps to the next line when they run out of width, for keys and tag lists.
struct FlowRow: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        arrange(in: proposal.width ?? .infinity, subviews: subviews).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let placed = arrange(in: bounds.width, subviews: subviews)
        for (subview, frame) in zip(subviews, placed.frames) {
            subview.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY), proposal: .unspecified)
        }
    }

    private func arrange(in width: CGFloat, subviews: Subviews) -> (frames: [CGRect], size: CGSize) {
        var frames: [CGRect] = []
        var x: CGFloat = 0, y: CGFloat = 0, rowHeight: CGFloat = 0, widest: CGFloat = 0
        for subview in subviews {
            let size = subview.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width {
                x = 0
                y += rowHeight + spacing
                rowHeight = 0
            }
            frames.append(CGRect(origin: CGPoint(x: x, y: y), size: size))
            x += size.width + spacing
            rowHeight = max(rowHeight, size.height)
            widest = max(widest, x - spacing)
        }
        return (frames, CGSize(width: widest, height: y + rowHeight))
    }
}

struct LegendItem: View {
    var label: String
    var color: Color
    var striped = false

    var body: some View {
        HStack(spacing: 4) {
            RoundedRectangle(cornerRadius: 2).fill(color.opacity(striped ? 0.45 : 1)).frame(width: 10, height: 10)
                .overlay(RoundedRectangle(cornerRadius: 2).stroke(Color.secondary.opacity(0.35), lineWidth: 0.5))
            Text(label).font(.caption).foregroundStyle(.secondary)
        }
    }
}

/// The dismissible banner for the last failed action.
struct ErrorBanner: View {
    @Bindable var store: HarborStore

    var body: some View {
        if let error = store.lastError {
            HStack(alignment: .firstTextBaseline) {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                VStack(alignment: .leading, spacing: 6) {
                    Text(error).textSelection(.enabled)
                    if store.lastErrorNeedsFullDiskAccess {
                        Button("Open Full Disk Access Settings") {
                            if let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles") {
                                NSWorkspace.shared.open(url)
                            }
                        }
                        .controlSize(.small)
                    }
                }
                Spacer()
                Button("Dismiss") { store.dismissError() }.buttonStyle(.borderless)
            }
            .padding(10)
            .background(.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 8))
        }
    }
}

/// What to do about harbord being installed but not answering.
struct DaemonStallNotice: View {
    let stall: DaemonStall

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 6) {
                Text(stall.message).fixedSize(horizontal: false, vertical: true)
                if let command = stall.command {
                    Text(command).font(.callout.monospaced()).textSelection(.enabled)
                }
            }
        }
    }
}

/// Shown instead of a page while harbord isn't answering. The service's own controls are here, since the Status page
/// they normally sit on can't load without it.
struct ConnectionBanner: View {
    var env: AppEnvironment

    var body: some View {
        if case .unreachable(let reason) = env.store.connection {
            ScrollView {
                VStack(spacing: 20) {
                    ContentUnavailableView {
                        Label("Can't reach harbord", systemImage: "bolt.horizontal.circle")
                    } description: {
                        Text("The Snug Harbor background service isn't answering. Check that it's installed and allowed to run.\n\(reason)")
                    } actions: {
                        Button("Try again") { Task { await env.store.refresh() } }
                    }
                    GroupBox { BackgroundServiceView(env: env).frame(maxWidth: .infinity, alignment: .leading).padding(4) }
                        .frame(maxWidth: 480)
                }
                .padding(20)
                .frame(maxWidth: .infinity)
            }
        }
    }
}

extension Schemas.ServiceState {
    var color: Color {
        switch self {
        case .running: .green
        case .starting, .stopping: .yellow
        case .unhealthy: .orange
        case .failed: .red
        case .stopped, .unavailable: .secondary
        }
    }
}

extension Schemas.StoreEntry {
    var stateColor: Color {
        switch state {
        case .ready: freshness == .overdue ? .orange : .green
        case .stowing, .updating: .blue
        case .pending: .secondary
        case .failed: .red
        case .removing, .offline: .orange
        }
    }
}

extension Schemas.Alert.SeverityPayload {
    var color: Color {
        switch self {
        case .info: .blue
        case .warning: .orange
        case .critical: .red
        }
    }

    var symbol: String {
        switch self {
        case .info: "info.circle.fill"
        case .warning: "exclamationmark.triangle.fill"
        case .critical: "xmark.octagon.fill"
        }
    }
}

extension OnboardingModel.ChecklistItem.Result {
    var symbol: String {
        switch self {
        case .pass: "checkmark.circle.fill"
        case .warn: "exclamationmark.triangle.fill"
        case .fail: "xmark.circle.fill"
        case .unknown: "questionmark.circle"
        }
    }

    var color: Color {
        switch self {
        case .pass: .green
        case .warn: .orange
        case .fail: .red
        case .unknown: .secondary
        }
    }
}

extension Schemas.SeaworthyCheck.ResultPayload {
    var symbol: String {
        switch self {
        case .pass: "checkmark.circle.fill"
        case .warn: "exclamationmark.triangle.fill"
        case .fail: "xmark.circle.fill"
        case .skipped: "minus.circle"
        }
    }

    var color: Color {
        switch self {
        case .pass: .green
        case .warn: .orange
        case .fail: .red
        case .skipped: .secondary
        }
    }
}

/// Category colours for storage breakdowns, stable across screens.
func categoryColor(_ category: Schemas.CatalogCategory) -> Color {
    switch category {
    case .reference: .blue
    case .medical: .red
    case .survival: .orange
    case .foodAgriculture: .green
    case .repairDiy: .brown
    case .education: .purple
    case .books: .indigo
    case .computing: .teal
    case .communications: .cyan
    case .language: .mint
    case .maps: Color(red: 0.2, green: 0.6, blue: 0.35)
    case .ai: .pink
    case .media: .yellow
    case .apps: .gray
    case .runtime: Color(white: 0.55)
    }
}

struct QRCodeView: View {
    var text: String

    var body: some View {
        if let image = QRCode.image(for: text, scale: 6) {
            Image(decorative: image, scale: 1)
                .interpolation(.none)
                .resizable()
                .aspectRatio(1, contentMode: .fit)
                .padding(8)
                .background(.white, in: RoundedRectangle(cornerRadius: 8))
                .accessibilityLabel("QR code for \(text)")
        }
    }
}
