import Foundation
import HarborAPI
import HarborKit
import Testing

@MainActor
@Suite struct NamesSummaryTests {
    private func names(sharing: Bool) async throws -> Schemas.LanNames {
        let store = try await connectedStore()
        await store.setSharing(sharing)
        return try #require(store.lanNames)
    }

    @Test func runningServersShowCountsAndATrustPageOnTheAddress() async throws {
        let n = try await names(sharing: true)
        let summary = NamesSummary(n, port: 80, sharing: true)
        #expect(summary.dns.tone == .good && summary.dns.text.contains("812") && summary.dns.text.contains("5,230"))
        #expect(summary.https.tone == .good)
        #expect(summary.trustURL == "http://192.168.1.20/#/trust")
        #expect(summary.certificate?.contains("6B:1E:0A:44") == true)
    }

    @Test func aNonStandardPortIsInTheTrustURL() async throws {
        let summary = NamesSummary(try await names(sharing: true), port: 8080, sharing: true)
        #expect(summary.trustURL == "http://192.168.1.20:8080/#/trust")
    }

    @Test func offWhileSharingIsOffIsNotAProblem() async throws {
        let summary = NamesSummary(try await names(sharing: false), port: 80, sharing: false)
        #expect(summary.dns == .init(text: "Off while sharing is off.", tone: .waiting))
        #expect(summary.https == .init(text: "Off while sharing is off.", tone: .waiting))
    }

    @Test func missingServersSayWhatToAdd() async throws {
        var n = try await names(sharing: true)
        n.dns.state = .unavailable
        n.https.state = .unavailable
        let summary = NamesSummary(n, port: 80, sharing: true)
        #expect(summary.dns.text.contains(NamesSummary.dnsItem) && summary.dns.tone == .waiting)
        #expect(summary.https.text.contains(NamesSummary.httpsItem) && summary.https.tone == .waiting)
    }

    @Test func aFailedServerIsAProblem() async throws {
        var n = try await names(sharing: true)
        n.dns.state = .failed
        n.https.state = .unhealthy
        n.https.reason = "Port 443 is in use"
        let summary = NamesSummary(n, port: 80, sharing: true)
        #expect(summary.dns.tone == .problem)
        #expect(summary.https == .init(text: "Port 443 is in use", tone: .problem))
    }

    @Test func anExpiredCertificateIsSaidSo() async throws {
        let n = try await names(sharing: true)
        let summary = NamesSummary(n, port: 80, sharing: true, now: Date(timeIntervalSince1970: 2_200_000_000))
        #expect(summary.certificate?.contains("expired") == true)
    }
}
