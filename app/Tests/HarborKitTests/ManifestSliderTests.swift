import Foundation
import HarborAPI
import HarborKit
import HarborMock
import Testing

/// Where a Manifest card's slider sits once a stow plan has been applied and its sheet closed. The sheet clears the
/// staged adds and removals when it closes, so from then on the position has to come from what is actually stowed.
@Suite @MainActor struct ManifestSliderTests {
    private func setup() async throws -> (HarborStore, ManifestModel) {
        let store = try await connectedStore()
        return (store, await loadedManifest(store))
    }

    /// Applies what is staged, as the Review stow plan sheet does, then closes the sheet the way the app does.
    private func applyStaged(_ store: HarborStore, _ manifest: ManifestModel) async throws {
        let model = StowPlanModel(store: store)
        await model.create(manifest.stowPlanRequest())
        if model.showsAcknowledgement { model.acknowledgementInput = model.stowPlan?.acknowledgement.text ?? "" }
        #expect(await model.apply())
        manifest.clearPicks()
    }

    @Test func aRemovedItemStaysOnTheLeft() async throws {
        let (store, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden && !$0.hasParams })
        #expect(manifest.isOnRight(item))

        manifest.moveLeft(item)
        #expect(!manifest.isOnRight(item), "staged for removal: on the left")
        try await applyStaged(store, manifest)

        // harbord marks the entries `removing` when the plan is applied and deletes them when the job ends.
        #expect(manifest.entries(for: item).allSatisfy { $0.state == .removing })
        #expect(!manifest.isStowed(item))
        #expect(!manifest.isOnRight(item), "the removal is queued and nothing is staged: it must stay on the left")
        #expect(!manifest.isMarkedForRemoval(item.id))
    }

    /// The slider has to stay on the left the whole time: while the entry is `removing`, and once it is deleted.
    @Test func aRemovedItemStaysOnTheLeftUntilTheRemovalJobEndsAndAfter() async throws {
        let api = try MockAdminAPI.fixture(
            fresh: false, options: .init(tick: .milliseconds(20), speed: 1000, resolveDelay: .zero))
        let store = HarborStore(api: api, helper: FakePrivilegedHelper())
        await store.refresh()
        let manifest = await loadedManifest(store)
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden && !$0.hasParams })

        manifest.moveLeft(item)
        try await applyStaged(store, manifest)

        await api.start() // let the mock's jobs run, so the removal job can end
        var gone = false
        for _ in 0..<200 {
            #expect(!manifest.isOnRight(item), "on the right at some point after the removal")
            if !store.stores.contains(where: { $0.supplyId == item.id }) { gone = true; break }
            try await Task.sleep(for: .milliseconds(25))
            await store.refresh()
        }
        await api.stop()
        #expect(gone, "the removal job should have finished and deleted the entry")
        #expect(manifest.entries(for: item).isEmpty)
        #expect(!manifest.isOnRight(item))
    }

    @Test func aRemovedItemCanBeStowedAgain() async throws {
        let (store, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden && !$0.hasParams && $0.status.available })
        manifest.moveLeft(item)
        try await applyStaged(store, manifest)

        manifest.moveRight(item)
        #expect(manifest.isPicked(item.id))
        #expect(manifest.isOnRight(item))
        let changes = manifest.stowPlanRequest().changes ?? []
        #expect(changes.count == 1, "one add, and no removal of entries that are already gone")
        if case .add = changes.first {} else { Issue.record("expected an add: \(changes)") }
    }

    @Test func slidingLeftAfterARemovalStagesNothingToRemove() async throws {
        let (store, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden && !$0.hasParams })
        manifest.moveLeft(item)
        try await applyStaged(store, manifest)

        // The card is already on the left, so there is nothing to slide, and a stale list must not invent entries.
        manifest.moveLeft(item)
        #expect(manifest.removals.isEmpty)
        #expect(!manifest.hasPendingChanges)
    }

    @Test func anAddedItemStaysOnTheRight() async throws {
        let (store, manifest) = try await setup()
        let item = try #require(manifest.supplies.first {
            !manifest.isStowed($0) && $0.status.available && !$0.hasParams && !$0.hidden
        })
        manifest.moveRight(item)
        #expect(manifest.isOnRight(item))
        try await applyStaged(store, manifest)

        #expect(manifest.isStowed(item))
        #expect(!manifest.entries(for: item).isEmpty)
        #expect(manifest.isOnRight(item), "stowed and nothing staged: it must stay on the right")
    }

    @Test func theRemovalNamesTheEntriesThatExistNow() async throws {
        let (_, manifest) = try await setup()
        let item = try #require(manifest.supplies.first { manifest.isStowed($0) && !$0.hidden && !$0.hasParams })
        manifest.markForRemoval(item)
        let removal = try #require(manifest.removals.first)
        #expect(Set(removal.storeIds) == Set(manifest.entries(for: item).map(\.id)))
    }
}
