import Foundation
import HarborAPI
import HarborKit
import HarborMock
import Testing

@testable import HarborUI

@Suite @MainActor struct NavigationTests {
    private func environment() async throws -> AppEnvironment {
        let defaults = UserDefaults(suiteName: "harbor-ui-tests")!
        defaults.removePersistentDomain(forName: "harbor-ui-tests")
        let env = AppEnvironment(
            api: try MockAdminAPI.fixture(options: .frozen),
            daemonService: FakeDaemonService(status: .enabled),
            helperService: FakeDaemonService(status: .enabled),
            helper: FakePrivilegedHelper(),
            updater: NoUpdater(),
            defaults: defaults,
            appVersion: "1")
        await env.store.refresh()
        await env.manifest.load()
        return env
    }

    @Test func theSidebarHasOnePagePerThing() {
        // No Stores page (it's the Manifest's stowed filter) and no Settings: Media and Photos are pages.
        #expect(Screen.allCases.map(\.rawValue) == ["status", "manifest", "media", "photos", "storage", "sharing", "seaworthy"])
    }

    @Test func everyPageHasATitleAndASymbol() {
        for screen in Screen.allCases {
            #expect(!screen.title.isEmpty)
            #expect(!screen.symbol.isEmpty)
        }
        #expect(Screen.media.title == "Media")
        #expect(Screen.photos.title == "Photos")
    }

    @Test(arguments: [
        (SeaworthyDestination.services, Screen.status), (.storage, .storage), (.sharing, .sharing),
        (.media, .media), (.photos, .photos), (.stowed, .manifest),
    ])
    func everySeaworthyButtonLandsOnAPage(destination: SeaworthyDestination, screen: Screen) async throws {
        let env = try await environment()
        env.screen = .seaworthy
        env.open(destination)
        #expect(env.screen == screen)
    }

    @Test func openingStowedItemsShowsTheManifestFilteredWhateverWasSet() async throws {
        let env = try await environment()
        env.screen = .storage
        env.manifest.filter = .all
        env.manifest.category = .reference
        env.manifest.search = "wiki"
        env.open(.stowed)
        #expect(env.screen == .manifest)
        #expect(env.manifest.filter == .stowedOrPlanned)
        #expect(env.manifest.category == nil)
        #expect(env.manifest.search.isEmpty)
    }

    @Test func otherDestinationsLeaveTheManifestAlone() async throws {
        let env = try await environment()
        env.manifest.filter = .all
        env.open(.media)
        env.open(.photos)
        #expect(env.manifest.filter == .all)
    }
}
