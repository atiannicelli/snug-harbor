import Foundation
import HarborAPI

/// How the Sharing page describes the DNS and HTTPS servers: one line each, and where to send a device that needs
/// the certificate.
public struct NamesSummary: Equatable, Sendable {
    public enum Tone: Equatable, Sendable { case good, waiting, problem }

    public struct Line: Equatable, Sendable {
        public var text: String
        public var tone: Tone

        public init(text: String, tone: Tone) {
            self.text = text
            self.tone = tone
        }
    }

    public var dns: Line
    public var https: Line
    /// The page a device opens to install the certificate. It uses the address, not a name, and plain HTTP, so it works
    /// before DNS is set up and before the certificate is trusted.
    public var trustURL: String?
    public var certificate: String?

    /// The catalog items that provide the two servers, by the title the Manifest shows.
    public static let dnsItem = "Ad blocking and local names (AdGuard Home)"
    public static let httpsItem = "Secure local web address (Caddy)"

    public init(_ names: Schemas.LanNames, port: Int, sharing: Bool, now: Date = Date()) {
        dns = Self.dnsLine(names, sharing: sharing)
        https = Self.httpsLine(names.https.state, reason: names.https.reason)
        let suffix = port == 80 ? "" : ":\(port)"
        trustURL = names.address.map { "http://\($0)\(suffix)/#/trust" }
        certificate = names.https.certificate.map { Self.certificateText($0.value1, now: now) }
    }

    private static func dnsLine(_ names: Schemas.LanNames, sharing: Bool) -> Line {
        let dns = names.dns
        switch dns.state {
        case .unavailable:
            return Line(text: "Not stowed. Add \"\(dnsItem)\" in the Manifest.", tone: .waiting)
        case .running:
            if let queries = dns.queries, let blocked = dns.blocked, queries > 0 {
                return Line(text: "Running. Blocked \(blocked.formatted()) of \(queries.formatted()) lookups in the last day.", tone: .good)
            }
            return Line(text: "Running. Point your router's first DNS server at \(names.address ?? "this Mac").", tone: .good)
        case .starting, .stopping:
            return Line(text: "Starting…", tone: .waiting)
        case .stopped:
            return Line(text: sharing ? (dns.reason ?? "Stopped.") : "Off while sharing is off.", tone: .waiting)
        case .unhealthy, .failed:
            return Line(text: dns.reason ?? "Not answering. See Services for the log.", tone: .problem)
        }
    }

    private static func httpsLine(_ state: Schemas.ServiceState, reason: String?) -> Line {
        switch state {
        case .unavailable:
            return Line(text: "Not stowed. Add \"\(httpsItem)\" in the Manifest.", tone: .waiting)
        case .running:
            return Line(text: "Running. Each device installs the certificate once.", tone: .good)
        case .starting, .stopping:
            return Line(text: "Starting…", tone: .waiting)
        case .stopped:
            return Line(text: reason == "Sharing is off" ? "Off while sharing is off." : (reason ?? "Stopped."), tone: .waiting)
        case .unhealthy, .failed:
            return Line(text: reason ?? "Not answering. See Services for the log.", tone: .problem)
        }
    }

    private static func certificateText(_ cert: Schemas.LanCertificate, now: Date) -> String {
        let years = Calendar.current.dateComponents([.year], from: now, to: cert.notAfter).year ?? 0
        let expiry = cert.notAfter < now ? "expired" : (years >= 1 ? "valid for \(years) more years" : "expires soon")
        return "Certificate \(expiry). Fingerprint \(cert.fingerprintSha256.prefix(23))…"
    }
}
