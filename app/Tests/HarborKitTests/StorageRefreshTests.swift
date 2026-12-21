import Foundation
import HarborAPI
import HarborKit
import HarborMock
import Testing

/// The photo library and media folders are counted in the background, so the first storage answer after harbord starts
/// leaves them out and nothing tells the app when they appear. The Storage page has to ask again.
@MainActor
@Suite struct StorageRefreshTests {
    private func hasPhotos(_ store: HarborStore) -> Bool {
        store.storage?.docks.contains { ($0.holdings ?? []).contains { $0.kind == .photos } } ?? false
    }

    @Test func refreshingStoragePicksUpWhatChangedSinceTheLastLoad() async throws {
        let store = try await connectedStore()
        let mock = try #require(store.api as? MockAdminAPI)
        #expect(!hasPhotos(store))
        await mock.storePhotos() // Immich is stowed and its library counted, and no event reaches the app
        #expect(!hasPhotos(store), "the app can't know yet")
        await store.refreshStorage()
        #expect(hasPhotos(store))
    }

    @Test func followingStorageKeepsItCurrentWithoutBeingTold() async throws {
        let store = try await connectedStore()
        let mock = try #require(store.api as? MockAdminAPI)
        let follow = Task { await store.followStorage(every: .milliseconds(20)) }
        defer { follow.cancel() }
        await mock.storePhotos()
        for _ in 0..<150 where !hasPhotos(store) {
            try await Task.sleep(for: .milliseconds(20))
        }
        #expect(hasPhotos(store))
    }

    @Test func refreshingStorageAlsoReloadsTheDrives() async throws {
        let store = try await connectedStore()
        let before = store.docks.map(\.id)
        await store.refreshStorage()
        #expect(store.docks.map(\.id) == before)
        #expect(!store.docks.isEmpty)
    }
}
