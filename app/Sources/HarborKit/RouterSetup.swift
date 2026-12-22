import Foundation
import HarborAPI

/// What the user needs to type into their router so every device finds this Mac by name: the Mac's hardware (MAC)
/// address for the DHCP reservation, and the address to hand out as the first DNS server.
public struct RouterSetup: Equatable, Sendable {
    /// A public DNS server for the router's second slot, so the house stays online when this Mac is off.
    public static let fallbackDNS = "1.1.1.1"

    public var interfaceName: String
    public var isWiFi: Bool
    /// The hardware address as `aa:bb:cc:dd:ee:ff`.
    public var macAddress: String
    public var ipv4: String
    public var routerIPv4: String?

    public init(interfaceName: String, isWiFi: Bool, macAddress: String, ipv4: String, routerIPv4: String?) {
        self.interfaceName = interfaceName
        self.isWiFi = isWiFi
        self.macAddress = macAddress
        self.ipv4 = ipv4
        self.routerIPv4 = routerIPv4
    }

    /// The connection the Mac reaches its router through: the one on the default route, else the first with an
    /// IPv4 address and a hardware address. `nil` when there isn't one, so the view can say so.
    public init?(_ lan: Schemas.LanState) {
        let usable = lan.interfaces.filter { ($0.ipv4 ?? "").isEmpty == false && ($0.mac ?? "").isEmpty == false }
        let defaultName = lan.network?.value1.interface
        guard let chosen = usable.first(where: { $0.name == defaultName }) ?? usable.first,
            let ipv4 = chosen.ipv4, let mac = chosen.mac
        else { return nil }
        self.init(
            interfaceName: chosen.name, isWiFi: chosen.kind == .wifi, macAddress: mac, ipv4: ipv4,
            routerIPv4: chosen.router ?? lan.network?.value1.routerIpv4)
    }

    /// The numbered steps to do in the router's admin page.
    public var steps: [String] {
        [
            "Reserve \(ipv4) for this Mac. In your router's DHCP settings, add a reservation (some call it a static "
                + "lease) for hardware address \(macAddress).",
            "Set the router's first DNS server to \(ipv4). Your router may call this the primary DNS or LAN DNS.",
            "Set a public DNS server, such as \(Self.fallbackDNS), as the second, so the house stays online when this Mac is off.",
        ]
    }

    /// Why a reservation made for this address might not match later.
    public var warnings: [String] {
        var out = [
            "Many routers don't treat the second DNS server as a strict fallback, so some ads may get through. "
                + "Devices also take a few minutes to pick up the new settings; restart Wi-Fi on a phone to hurry it."
        ]
        if isWiFi {
            out.insert(
                "This Mac is on Wi-Fi (\(interfaceName)). macOS can use a different, private hardware address for each "
                    + "network. Set Private Wi-Fi Address to Off or Fixed for this network in System Settings, or the "
                    + "reservation won't match. Ethernet avoids this.", at: 0)
        }
        return out
    }

    /// The reservation as plain text, for the Copy button and for pasting into a router app.
    public var summary: String {
        var lines = ["Hardware (MAC) address: \(macAddress)", "Reserve address: \(ipv4)"]
        if let routerIPv4 { lines.append("Router: \(routerIPv4)") }
        lines.append("First DNS server: \(ipv4)")
        lines.append("Second DNS server: \(Self.fallbackDNS)")
        return lines.joined(separator: "\n")
    }
}
