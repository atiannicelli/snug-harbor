import Foundation
import HarborAPI
import HarborKit
import HarborMock
import Testing

@Suite @MainActor struct ManifestFilterTests {
    private func setup() async throws -> (HarborStore, ManifestModel) {
        let store = try await connectedStore()
        return (store, await loadedManifest(store))
    }

    @Test func showsEverythingByDefault() async throws {
        let (_, manifest) = try await setup()
        #expect(manifest.filter == .all)
        #expect(manifest.filteredSupplies.contains { !manifest.isStowed($0) })
    }

    @Test func stowedOrPlannedShowsOnlyThose() async throws {
        let (_, manifest) = try await setup()
        let everything = manifest.filteredSupplies.count
        manifest.filter = .stowedOrPlanned
        let shown = manifest.filteredSupplies
        #expect(!shown.isEmpty)
        #expect(shown.count < everything)
        #expect(shown.allSatisfy { manifest.isStowed($0) })
    }

    @Test func anItemStagedToAddAppearsBeforeItIsStowed() async throws {
        let (_, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { !manifest.isStowed($0) && $0.status.available && !$0.hasParams && !$0.hidden })
        manifest.filter = .stowedOrPlanned
        #expect(!manifest.filteredSupplies.contains { $0.id == item.id })
        manifest.pick(item)
        #expect(manifest.filteredSupplies.contains { $0.id == item.id })
        manifest.unpick(item.id)
        #expect(!manifest.filteredSupplies.contains { $0.id == item.id })
    }

    @Test func anItemStagedForRemovalIsStillStowedSoItStaysListed() async throws {
        let (_, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden })
        manifest.filter = .stowedOrPlanned
        manifest.markForRemoval(item)
        #expect(manifest.filteredSupplies.contains { $0.id == item.id })
    }

    @Test func theFilterCombinesWithTheCategoryAndTheSearch() async throws {
        let (_, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden })
        manifest.filter = .stowedOrPlanned
        manifest.category = item.category
        #expect(manifest.filteredSupplies.allSatisfy { $0.category == item.category && manifest.isStowed($0) })
        manifest.search = "zzzz-no-such-item"
        #expect(manifest.filteredSupplies.isEmpty)
    }

    @Test func theCountMatchesWhatTheFilterShowsWithNothingElseNarrowingIt() async throws {
        let (_, manifest) = try await setup()
        manifest.showUnavailable = true
        manifest.filter = .stowedOrPlanned
        #expect(manifest.stowedOrPlannedCount == manifest.filteredSupplies.count)
    }

    @Test func anItemsEntriesAreItsStoreEntries() async throws {
        let (store, manifest) = try await setup()
        let stowed = try #require(manifest.supplies.first { manifest.isStowed($0) })
        let entries = manifest.entries(for: stowed)
        #expect(!entries.isEmpty)
        #expect(entries.allSatisfy { $0.supplyId == stowed.id })
        #expect(Set(entries.map(\.id)) == Set(stowed.status.storeIds).intersection(store.stores.map(\.id)))
        let unstowed = try #require(manifest.supplies.first { !manifest.isStowed($0) })
        #expect(manifest.entries(for: unstowed).isEmpty)
    }

    @Test func failedEntriesAreCountedForTheBadge() async throws {
        let (store, manifest) = try await setup()
        #expect(manifest.failedEntryCount == store.stores.filter { $0.state == .failed }.count)
    }

    @Test func theFilterHasPlainNames() {
        #expect(ManifestModel.Filter.allCases.map(\.title) == ["All items", "Stowed or planned"])
    }
}
