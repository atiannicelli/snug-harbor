import Foundation
import HarborAPI

/// What the Storage page's bar for one drive shows, and the key that explains each part of it.
///
/// The bar is the drive's whole capacity, left to right: what isn't Snug Harbor's, what it has stowed, and then the free
/// space. Two further parts of the free space only appear when they matter: the extra room an update needs while the old
/// copy is still there, and the reserve Snug Harbor keeps empty. They matter when the drive is tight, so that's when the
/// bar shows them. Everything drawn has an entry in `legend`, so the page never shows an unexplained colour.
public struct StorageBar: Equatable, Sendable {
    public enum Kind: String, CaseIterable, Sendable {
        case other, stores, extra, free, reserve

        /// The name in the key and in the segment's tooltip.
        public var label: String {
            switch self {
            case .other: "Everything else on this drive"
            case .stores: "Stowed items"
            case .extra: "Extra room needed while updating"
            case .free: "Free"
            case .reserve: "Kept free"
            }
        }

        /// One sentence saying what the part is.
        public var explanation: String {
            switch self {
            case .other: "Files that aren't stowed items: your own files, the photo library, media folders and macOS."
            case .stores: "Items you've stowed from the manifest."
            case .extra: "Space an update needs while the old copy is still there. Shown when the drive is tight."
            case .free: "Space nothing is using."
            case .reserve: "Space Snug Harbor leaves empty so the drive never fills up completely. Shown when the drive is tight."
            }
        }
    }

    public struct Segment: Equatable, Identifiable, Sendable {
        public var kind: Kind
        public var bytes: Int64
        public var id: Kind { kind }
    }

    /// The parts of the bar from left to right. Parts with no bytes are left out.
    public var segments: [Segment]
    public var capacity: Int64
    /// Whether the extra-room and reserve parts are drawn.
    public var tight: Bool
    private let free: Int64
    private let storesUsed: Int64

    /// - Parameters:
    ///   - capacity: the drive's size.
    ///   - free: space nothing is using.
    ///   - storesUsed: the recorded size of the stowed items on this drive.
    ///   - reserve: what Snug Harbor keeps free.
    ///   - peak: the most the drive's stowed items need at once, counting an update in progress, or nil when unknown.
    ///   - fit: the stow plan's verdict for this drive, or nil when unknown.
    public init(capacity: Int64, free: Int64, storesUsed: Int64, reserve: Int64, peak: Int64?, fit: Schemas.FitStatus?) {
        let free = max(0, free)
        let storesUsed = max(0, storesUsed)
        // "Tight" is what the page already calls it elsewhere: the plan says amber or red, or the drive is already
        // down into its reserve.
        let tight = fit == .amber || fit == .red || free < reserve
        let other = max(0, capacity - free - storesUsed)
        let extra = tight ? min(free, max(0, (peak ?? 0) - storesUsed)) : 0
        let kept = tight ? min(max(0, reserve), free - extra) : 0
        let rest = max(0, free - extra - kept)
        self.capacity = capacity
        self.free = free
        self.storesUsed = storesUsed
        self.tight = tight
        segments = [
            Segment(kind: .other, bytes: other),
            Segment(kind: .stores, bytes: storesUsed),
            Segment(kind: .extra, bytes: extra),
            Segment(kind: .free, bytes: rest),
            Segment(kind: .reserve, bytes: kept),
        ].filter { $0.bytes > 0 }
    }

    /// The key: every part drawn in the bar, in the same order, with its size.
    public var legend: [Segment] { segments }

    /// What a screen reader says for the bar, since colour and stripes carry no meaning without sight.
    public var summary: String {
        let used = Format.bytes(storesUsed)
        let size = Format.bytes(capacity)
        var text = "Stowed items use \(used) of \(size). \(Format.bytes(free)) is free."
        if tight { text += " The drive is tight." }
        return text
    }
}
