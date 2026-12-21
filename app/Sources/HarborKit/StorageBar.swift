import Foundation
import HarborAPI

/// What the Storage page's bar for one drive shows, and the key that names each part of it.
///
/// The bar is the drive's whole capacity, left to right: what isn't Snug Harbor's, then Snug Harbor's own data (the photo
/// library, the media folders and the stowed items), and then the free space. Snug Harbor's data is drawn taller, as one
/// block, and the stowed items in it are split by type, so the bar shows what it is made of and not only how big it is.
/// Two further parts of the free space only appear when they
/// matter: the extra room an update needs while the old copy is still there, and the reserve Snug Harbor keeps empty.
/// They matter when the drive is tight, so that's when the bar shows them. Everything drawn has an entry in `legend`,
/// with the same name and symbol, so the page never shows an unexplained colour.
public struct StorageBar: Equatable, Sendable {
    public enum Part: Hashable, Sendable {
        /// Everything on the drive that Snug Harbor doesn't account for: macOS, your own files, caches.
        case other
        /// Immich's photo library. Not a store entry, so it isn't part of the stowed total.
        case photos
        /// Jellyfin's media folders. Not a store entry either.
        case media
        /// Stowed items of one type, such as maps or books.
        case stowed(Schemas.CatalogCategory)
        /// Stowed items when the daemon sent no breakdown by type.
        case stowedUnsorted
        case extra, free, reserve

        /// The name in the key and in the segment's tooltip.
        public var label: String {
            switch self {
            case .other: "Everything else on this drive"
            case .photos: "Photos"
            case .media: "Media files"
            case .stowed(let category): Format.category(category)
            case .stowedUnsorted: "Stowed items"
            case .extra: "Extra room needed while updating"
            case .free: "Free"
            case .reserve: "Kept free"
            }
        }

        /// The SF Symbol in the key. Photos and media use the ones of their sidebar pages, and a stowed type uses its
        /// manifest category's symbol, so a type looks the same here as where you stowed it.
        public var symbol: String {
            switch self {
            case .other: "folder"
            case .photos: "photo.on.rectangle"
            case .media: "play.rectangle.on.rectangle"
            case .stowed(let category): Format.categorySymbol(category)
            case .stowedUnsorted: "shippingbox"
            case .extra: "arrow.triangle.2.circlepath"
            case .free: "circle.dashed"
            case .reserve: "shield"
            }
        }

        /// One sentence saying what the part is.
        public var explanation: String {
            switch self {
            case .other: "Files that aren't Snug Harbor's: your own files, macOS and caches."
            case .photos: "The photo library Immich keeps for phones' backups. It isn't a stowed item."
            case .media: "The films, shows, music and audiobooks Jellyfin plays. They aren't stowed items."
            case .stowed(let category): "Stowed items of this type: \(Format.category(category))."
            case .stowedUnsorted: "Items you've stowed from the manifest."
            case .extra: "Space an update needs while the old copy is still there. Shown when the drive is tight."
            case .free: "Space nothing is using."
            case .reserve: "Space Snug Harbor leaves empty so the drive never fills up completely. Shown when the drive is tight."
            }
        }

        /// Whether the part is one of the stowed items.
        public var isStowed: Bool {
            switch self {
            case .stowed, .stowedUnsorted: true
            default: false
            }
        }

        /// Whether the part is Snug Harbor's own data: the stowed items, the photo library and the media folders. The
        /// bar draws these taller than the rest, as one block. The photos and media aren't stowed items, but they are
        /// what Snug Harbor keeps on the drive, so they belong with them and not with "everything else".
        public var isSnugHarborData: Bool { isStowed || self == .photos || self == .media }
    }

    public struct Segment: Equatable, Identifiable, Sendable {
        public var part: Part
        public var bytes: Int64
        public var id: Part { part }
        /// Drawn taller than the rest of the bar.
        public var isTall: Bool { part.isSnugHarborData }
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
    ///   - categories: the stowed items by type, from the stow plan. They are scaled to `storesUsed` if they differ.
    ///   - holdings: the photo library and media folders on this drive, when harbord has counted them.
    public init(
        capacity: Int64, free: Int64, storesUsed: Int64, reserve: Int64, peak: Int64?, fit: Schemas.FitStatus?,
        categories: [Schemas.CategoryBytes] = [], holdings: [Schemas.DockHolding] = []
    ) {
        let free = max(0, free)
        let storesUsed = max(0, storesUsed)
        // "Tight" is what the page already calls it elsewhere: the plan says amber or red, or the drive is already
        // down into its reserve.
        let tight = fit == .amber || fit == .red || free < reserve
        // The stowed items can't be drawn bigger than the space in use: a recorded size that disagrees with the drive
        // (they are counted differently) would otherwise push the parts past the end of the bar.
        let inUse = max(0, capacity - free)
        let stowed = min(storesUsed, inUse)
        // Space in use that isn't a stowed item. The photo library and media folders come out of it, never more than
        // is there, so a stale or oversized count can't make the parts add up to more than the drive.
        let outside = inUse - stowed
        let photos = min(outside, max(0, Self.sum(holdings, .photos)))
        let media = min(outside - photos, max(0, Self.sum(holdings, .media)))
        let other = outside - photos - media
        let extra = tight ? min(free, max(0, (peak ?? 0) - storesUsed)) : 0
        let kept = tight ? min(max(0, reserve), free - extra) : 0
        let rest = max(0, free - extra - kept)
        self.capacity = capacity
        self.free = free
        self.storesUsed = storesUsed
        self.tight = tight
        segments = ([
            Segment(part: .other, bytes: other),
            Segment(part: .photos, bytes: photos),
            Segment(part: .media, bytes: media),
        ] + Self.stowedSegments(total: stowed, categories: categories) + [
            Segment(part: .extra, bytes: extra),
            Segment(part: .free, bytes: rest),
            Segment(part: .reserve, bytes: kept),
        ]).filter { $0.bytes > 0 }
    }

    private static func sum(_ holdings: [Schemas.DockHolding], _ kind: Schemas.DockHolding.KindPayload) -> Int64 {
        holdings.filter { $0.kind == kind }.reduce(0) { $0 + Int64($1.bytes) }
    }

    /// The stowed items split by type, largest first, adding up to exactly `total`. The stow plan's per-type sizes can
    /// differ a little from the recorded total (it works from the same entries but can be mid-update), so they set the
    /// proportions and `total` the size. With no breakdown the stowed items are one part.
    private static func stowedSegments(total: Int64, categories: [Schemas.CategoryBytes]) -> [Segment] {
        guard total > 0 else { return [] }
        let sized = categories.filter { $0.bytes > 0 }.sorted {
            $0.bytes != $1.bytes ? $0.bytes > $1.bytes : $0.category.rawValue < $1.category.rawValue
        }
        let sum = sized.reduce(Int64(0)) { $0 + Int64($1.bytes) }
        guard sum > 0 else { return [Segment(part: .stowedUnsorted, bytes: total)] }
        var segments = sized.map { entry in
            Segment(part: .stowed(entry.category), bytes: Int64(Double(total) * Double(entry.bytes) / Double(sum)))
        }
        // Rounding down leaves a few bytes over; the largest type takes them, so the parts add up to `total`.
        let leftover = total - segments.reduce(0) { $0 + $1.bytes }
        if leftover != 0, !segments.isEmpty { segments[0].bytes += leftover }
        return segments
    }

    /// The key: every part drawn in the bar, in the same order, with its size.
    public var legend: [Segment] { segments }

    /// What a screen reader says for the bar, since colour and stripes carry no meaning without sight.
    public var summary: String {
        let used = Format.bytes(storesUsed)
        let size = Format.bytes(capacity)
        var text = "Stowed items use \(used) of \(size)."
        for held in segments where held.part == .photos || held.part == .media {
            text += " \(held.part.label) \(Format.bytes(held.bytes))."
        }
        text += " \(Format.bytes(free)) is free."
        if tight { text += " The drive is tight." }
        return text
    }
}
