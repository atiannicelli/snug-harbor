import Foundation

/// How wide each part of a storage bar is drawn.
public enum BarLayout {
    /// The widths of parts of `bytes` out of `total`, laid side by side in `available` points with `gap` between them.
    /// Each part gets its share of what is left after the gaps. A part too small to see still gets `sliver` points, and
    /// the others give up that much, so the parts, with their gaps, never come to more than `available`.
    public static func widths(
        for bytes: [Int64], total: Int64, available: Double, gap: Double = 1, sliver: Double = 2
    ) -> [Double] {
        guard !bytes.isEmpty else { return [] }
        let usable = max(0, available - gap * Double(bytes.count - 1))
        let shares = bytes.map { usable * Double($0) / Double(max(total, 1)) }
        let tiny = shares.filter { $0 < sliver }.count
        let roomy = shares.filter { $0 >= sliver }.reduce(0, +)
        let scale = roomy > 0 ? min(1, max(0, usable - Double(tiny) * sliver) / roomy) : 1
        return shares.map { $0 < sliver ? sliver : $0 * scale }
    }
}
