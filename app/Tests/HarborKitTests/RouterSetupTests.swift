import Foundation
import HarborAPI
import HarborKit
import Testing

@MainActor
@Suite struct RouterSetupTests {
    @Test func usesTheDefaultRouteConnectionFromTheFixture() async throws {
        let lan = try #require(try await connectedStore().lan)
        let setup = try #require(RouterSetup(lan))
        #expect(setup.interfaceName == "en0")
        #expect(setup.macAddress == "a4:fc:14:2e:91:07")
        #expect(setup.ipv4 == "192.168.1.20")
        #expect(setup.routerIPv4 == "192.168.1.1")
        #expect(!setup.isWiFi)
    }

    @Test func stepsNameTheMacAddressAndBothDNSServers() {
        let setup = RouterSetup(
            interfaceName: "en0", isWiFi: false, macAddress: "a4:fc:14:2e:91:07", ipv4: "192.168.1.20", routerIPv4: "192.168.1.1")
        #expect(setup.steps.count == 3)
        #expect(setup.steps[0].contains("a4:fc:14:2e:91:07") && setup.steps[0].contains("192.168.1.20"))
        #expect(setup.steps[1].contains("first DNS server") && setup.steps[1].contains("192.168.1.20"))
        #expect(setup.steps[2].contains(RouterSetup.fallbackDNS))
        #expect(setup.summary.contains("First DNS server: 192.168.1.20"))
        #expect(setup.summary.contains("Second DNS server: \(RouterSetup.fallbackDNS)"))
    }

    @Test func wifiWarnsAboutPrivateAddressesAndEthernetDoesNot() {
        func setup(wifi: Bool) -> RouterSetup {
            RouterSetup(interfaceName: "en1", isWiFi: wifi, macAddress: "aa:bb:cc:dd:ee:ff", ipv4: "10.0.0.5", routerIPv4: nil)
        }
        #expect(setup(wifi: true).warnings.contains { $0.contains("Private Wi-Fi Address") })
        #expect(!setup(wifi: false).warnings.contains { $0.contains("Private Wi-Fi Address") })
        #expect(setup(wifi: false).warnings.contains { $0.contains("strict fallback") })
    }
}
