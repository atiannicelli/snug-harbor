import Foundation
import HarborKit
import Testing

@Suite struct BarLayoutTests {
    private func used(_ widths: [Double], gap: Double = 1) -> Double {
        widths.reduce(0, +) + gap * Double(max(0, widths.count - 1))
    }

    @Test func partsAreProportionalToTheirSize() {
        let widths = BarLayout.widths(for: [100, 300, 600], total: 1000, available: 1002, gap: 1)
        #expect(widths.count == 3)
        // 1000 points once the two gaps are taken out.
        #expect(abs(widths[0] - 100) < 0.001)
        #expect(abs(widths[1] - 300) < 0.001)
        #expect(abs(widths[2] - 600) < 0.001)
    }

    @Test func aTinyPartStillGetsASliverYouCanSee() {
        let widths = BarLayout.widths(for: [1, 999_999], total: 1_000_000, available: 500)
        #expect(widths[0] == 2)
    }

    @Test func manyTinyPartsNeverRunPastTheEndOfTheBar() {
        // The bug this guards against: eleven stowed types, most of them tiny, each given a 2 point minimum on top of
        // its share, pushed the bar past the edge of its card.
        let bytes: [Int64] = [120_500, 87_500, 27_400, 14_800, 9_500, 8_700, 8_300, 6_200, 300, 200, 100] + [258_000, 458_000]
        let total = bytes.reduce(0, +)
        for available in [300.0, 800, 1540] {
            let widths = BarLayout.widths(for: bytes, total: total, available: available)
            #expect(used(widths) <= available + 0.001, "available \(available): used \(used(widths))")
            #expect(widths.allSatisfy { $0 >= 2 })
        }
    }

    @Test func slackIsOnlyEverRoundingWhenNothingIsTiny() {
        let widths = BarLayout.widths(for: [250, 250, 500], total: 1000, available: 702)
        #expect(abs(used(widths) - 702) < 0.001)
    }

    @Test func noPartsOrNoRoomIsHandled() {
        #expect(BarLayout.widths(for: [], total: 100, available: 500).isEmpty)
        let none = BarLayout.widths(for: [50, 50], total: 100, available: 0)
        #expect(none.allSatisfy { $0 >= 0 })
        #expect(BarLayout.widths(for: [10], total: 0, available: 100).count == 1)
    }
}
