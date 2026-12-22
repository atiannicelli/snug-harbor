import Foundation
import Observation
import HarborAPI

/// The manifest browser: categories, items, variants, loadouts, and the adds/removals staged for the next stow plan.
@MainActor
@Observable
public final class ManifestModel {
    /// An item the user moved right (to add), waiting to go into a stow plan.
    public struct Pick: Identifiable, Equatable, Sendable {
        public var id: String { supplyId }
        public var supplyId: String
        public var title: String
        public var variant: String
        public var region: Schemas.Region?

        public init(supplyId: String, title: String, variant: String, region: Schemas.Region? = nil) {
            self.supplyId = supplyId
            self.title = title
            self.variant = variant
            self.region = region
        }
    }

    /// A stowed item the user moved left (to remove), waiting to go into a stow plan.
    public struct Removal: Identifiable, Equatable, Sendable {
        public var id: String { supplyId }
        public var supplyId: String
        public var storeIds: [String]
        public var title: String
        public var approxBytes: Int64

        public init(supplyId: String, storeIds: [String], title: String, approxBytes: Int64) {
            self.supplyId = supplyId
            self.storeIds = storeIds
            self.title = title
            self.approxBytes = approxBytes
        }
    }

    /// Which items the Manifest lists, on top of the category and the search.
    public enum Filter: String, CaseIterable, Identifiable, Sendable {
        case all
        /// Items that are stowed on a drive, or that the user has staged to add. Staged removals are still stowed.
        case stowedOrPlanned

        public var id: String { rawValue }

        public var title: String {
            switch self {
            case .all: "All items"
            case .stowedOrPlanned: "Stowed or planned"
            }
        }
    }

    public let store: HarborStore
    public private(set) var categories: [Schemas.CategoryInfo] = []
    public private(set) var supplies: [Schemas.SupplySummary] = []
    public private(set) var loadouts: [Schemas.Loadout] = []
    public private(set) var isLoading = false
    public private(set) var loadError: String?
    @ObservationIgnored private var loadedRevision: Int?

    /// `nil` shows every category.
    public var category: Schemas.CatalogCategory?
    public var search = ""
    /// Show items that belong to a later phase.
    public var showUnavailable = false
    /// Whether to list everything, or only what is stowed or planned to be.
    public var filter: Filter = .all
    public private(set) var picks: [Pick] = []
    public private(set) var removals: [Removal] = []
    /// The drive new items go to; `nil` lets harbord choose the primary drive.
    public var targetDockId: String?

    public init(store: HarborStore) {
        self.store = store
    }

    public func load(force: Bool = false) async {
        guard force || loadedRevision != store.manifestRevision else { return }
        isLoading = true
        defer { isLoading = false }
        let api = store.api
        do {
            async let categories = APIError.unwrap(api.listCategories()) { try $0.ok.body.json.categories }
            async let supplies = APIError.unwrap(api.listSupplies()) { try $0.ok.body.json.items }
            async let loadouts = APIError.unwrap(api.listLoadouts()) { try $0.ok.body.json.loadouts }
            self.categories = try await categories
            self.supplies = try await supplies
            self.loadouts = try await loadouts
            loadError = nil
            loadedRevision = store.manifestRevision
        } catch {
            loadError = HarborStore.describe(error)
        }
    }

    public var filteredSupplies: [Schemas.SupplySummary] {
        let terms = search.lowercased().split(separator: " ").map(String.init)
        return supplies.filter { item in
            if item.hidden { return false }
            if let category, item.category != category { return false }
            if filter == .stowedOrPlanned && !isStowedOrPlanned(item) { return false }
            if !showUnavailable && !item.status.available && item.status.unavailableReason == .laterPhase { return false }
            guard !terms.isEmpty else { return true }
            let haystack = ([item.title, item.summary, item.publisher ?? ""] + (item.tags ?? [])).joined(separator: " ").lowercased()
            return terms.allSatisfy(haystack.contains)
        }
    }

    /// Items in the left column ("Available"): not stowed (and not staged to add), plus stowed items staged for removal.
    public var leftSupplies: [Schemas.SupplySummary] {
        filteredSupplies.filter { !isOnRight($0) }
    }

    /// Items in the right column ("On Snug Harbor"): stowed (unless staged for removal), plus items staged to add.
    public var rightSupplies: [Schemas.SupplySummary] {
        filteredSupplies.filter { isOnRight($0) }
    }

    public func supplies(in category: Schemas.CatalogCategory) -> [Schemas.SupplySummary] {
        filteredSupplies.filter { $0.category == category }
    }

    public func supply(id: String) -> Schemas.SupplySummary? {
        supplies.first { $0.id == id }
    }

    /// Whether the item has a store entry that is staying, including one that is still downloading.
    ///
    /// This reads the live store list, not `item.status.storeIds`. The supply list names the entries an item had when
    /// it was loaded, and it is only loaded again when the manifest changes, so it goes stale as soon as something is
    /// stowed or removed. Trusting it put a removed item's slider back on the right, and sliding it left again asked
    /// for a stow plan that removed entries which were no longer there.
    ///
    /// An entry that is being removed doesn't count. harbord marks it `removing` when it queues the removal, which is
    /// before the plan finishes applying, and only deletes it when the job ends, which can take a while for a big book
    /// on an external drive. In between, the item is already gone as far as anyone is concerned.
    public func isStowed(_ item: Schemas.SupplySummary) -> Bool {
        store.stores.contains { $0.supplyId == item.id && $0.state != .removing }
    }

    /// Stowed (including while it downloads, which already has a store entry), or staged to be added.
    public func isStowedOrPlanned(_ item: Schemas.SupplySummary) -> Bool {
        isStowed(item) || isPicked(item.id)
    }

    /// How many items the "Stowed or planned" filter shows before the category and search narrow it.
    public var stowedOrPlannedCount: Int {
        supplies.filter { !$0.hidden && isStowedOrPlanned($0) }.count
    }

    /// An item's store entries: one for most items, several for one with parameters, such as a map of two regions.
    public func entries(for item: Schemas.SupplySummary) -> [Schemas.StoreEntry] {
        store.stores.filter { $0.supplyId == item.id }.sorted { ($0.label ?? $0.title, $0.id) < ($1.label ?? $1.title, $1.id) }
    }

    /// How many stowed items failed on their last run, for the sidebar badge.
    public var failedEntryCount: Int {
        store.stores.filter { $0.state == .failed }.count
    }

    /// Whether the card belongs in the right ("On Snug Harbor") column.
    public func isOnRight(_ item: Schemas.SupplySummary) -> Bool {
        (isStowed(item) && !isMarkedForRemoval(item.id)) || isPicked(item.id)
    }

    /// Actual stowed bytes for an item from the live store list, or its default variant estimate.
    public func stowedBytes(_ item: Schemas.SupplySummary) -> Int64 {
        let actual: Int64 = entries(for: item)
            .compactMap(\.bytes)
            .reduce(0) { $0 + Int64($1) }
        if actual > 0 { return actual }
        return defaultVariant(item)?.approxBytes ?? 0
    }

    /// Items with parameters need a region before they can be planned.
    public func needsRegion(_ item: Schemas.SupplySummary) -> Bool {
        item.hasParams
    }

    public func defaultVariant(_ item: Schemas.SupplySummary) -> Schemas.SupplySummary.VariantsPayloadPayload? {
        item.variants.first { $0.id == item.defaultVariant } ?? item.variants.first
    }

    // MARK: Picks & Removals (Board movement)

    public func pick(_ item: Schemas.SupplySummary, variant: String? = nil, region: Schemas.Region? = nil) {
        removals.removeAll { $0.supplyId == item.id }
        let pick = Pick(supplyId: item.id, title: item.title, variant: variant ?? item.defaultVariant, region: region)
        if let index = picks.firstIndex(where: { $0.supplyId == item.id }) {
            picks[index] = pick
        } else {
            picks.append(pick)
        }
    }

    public func unpick(_ supplyId: String) {
        picks.removeAll { $0.supplyId == supplyId }
    }

    public func isPicked(_ supplyId: String) -> Bool {
        picks.contains { $0.supplyId == supplyId }
    }

    public func markForRemoval(_ item: Schemas.SupplySummary) {
        guard isStowed(item) else { return }
        picks.removeAll { $0.supplyId == item.id }
        let removal = Removal(
            supplyId: item.id,
            storeIds: entries(for: item).filter { $0.state != .removing }.map(\.id),
            title: item.title,
            approxBytes: stowedBytes(item)
        )
        if let index = removals.firstIndex(where: { $0.supplyId == item.id }) {
            removals[index] = removal
        } else {
            removals.append(removal)
        }
    }

    public func unmarkRemoval(_ supplyId: String) {
        removals.removeAll { $0.supplyId == supplyId }
    }

    public func isMarkedForRemoval(_ supplyId: String) -> Bool {
        removals.contains { $0.supplyId == supplyId }
    }

    /// Moves a card to the right ("On Snug Harbor"): cancels a pending removal, or stages a new add.
    public func moveRight(_ item: Schemas.SupplySummary, variant: String? = nil, region: Schemas.Region? = nil) {
        if isMarkedForRemoval(item.id) {
            unmarkRemoval(item.id)
        } else if !isStowed(item), item.status.available {
            pick(item, variant: variant, region: region)
        }
    }

    /// Moves a card to the left ("Available"): cancels a pending add, or stages a stowed item for removal.
    public func moveLeft(_ item: Schemas.SupplySummary) {
        if isPicked(item.id) {
            unpick(item.id)
        } else if isStowed(item) {
            markForRemoval(item)
        }
    }

    public var hasPendingChanges: Bool {
        !picks.isEmpty || !removals.isEmpty
    }

    public func clearPicks() {
        picks.removeAll()
        removals.removeAll()
    }

    /// The manifest sizes of the picks; the stow plan replaces these with resolved sizes.
    public var approxPickedBytes: Int64 {
        picks.reduce(0) { total, pick in
            let variant = supply(id: pick.supplyId)?.variants.first { $0.id == pick.variant }
            return total + (variant?.approxBytes ?? 0)
        }
    }

    /// Approximate bytes freed by staged removals.
    public var approxRemovalBytes: Int64 {
        removals.reduce(0) { $0 + $1.approxBytes }
    }

    public func stowPlanRequest() -> Schemas.StowPlanRequest {
        var changes: [Schemas.StowPlanChange] = []
        for removal in removals {
            for storeId in removal.storeIds {
                changes.append(.remove(.init(op: .remove, storeId: storeId)))
            }
        }
        for pick in picks {
            changes.append(.add(.init(
                op: .add,
                supplyId: pick.supplyId,
                variant: pick.variant,
                params: pick.region.map { Schemas.Params(region: $0) },
                dockId: targetDockId
            )))
        }
        return .init(changes: changes)
    }

    public static func loadoutRequest(_ loadout: Schemas.Loadout, region: Schemas.Region?, dockId: String?) -> Schemas.StowPlanRequest {
        .init(loadout: .init(id: loadout.id, dockId: dockId, params: region.map { Schemas.Params(region: $0) }))
    }

    public static func removalRequest(_ entries: [Schemas.StoreEntry]) -> Schemas.StowPlanRequest {
        .init(changes: entries.map { .remove(.init(op: .remove, storeId: $0.id)) })
    }

    public static func moveRequest(_ entry: Schemas.StoreEntry, to dockId: String) -> Schemas.StowPlanRequest {
        .init(changes: [.move(.init(op: .move, storeId: entry.id, dockId: dockId))])
    }

    public static func variantRequest(_ entry: Schemas.StoreEntry, variant: String) -> Schemas.StowPlanRequest {
        .init(changes: [.change(.init(op: .change, storeId: entry.id, variant: variant))])
    }

    // MARK: Regions

    public func searchRegions(_ query: String) async -> [Schemas.RegionEntry] {
        let query = query.trimmingCharacters(in: .whitespaces)
        guard !query.isEmpty else { return [] }
        return (try? await APIError.unwrap(store.api.listRegions(query: .init(q: query, limit: 20))) {
            try $0.ok.body.json.regions
        }) ?? []
    }

    public static func region(_ entry: Schemas.RegionEntry) -> Schemas.Region {
        .init(id: entry.id, name: entry.parentName.map { "\(entry.name), \($0)" } ?? entry.name, bbox: entry.bbox)
    }

    public static func loadoutNeedsRegion(_ loadout: Schemas.Loadout) -> Bool {
        loadout.needsParams?.contains("region") ?? false
    }
}
