import Foundation
import HarborAPI
import HarborKit
import Testing

@Suite struct StorageBarTests {
    private func total(_ bar: StorageBar) -> Int64 { bar.segments.reduce(0) { $0 + $1.bytes } }
    private func kinds(_ bar: StorageBar) -> [StorageBar.Kind] { bar.segments.map(\.kind) }

    @Test func aRoomyDriveShowsOnlyWhatIsThere() {
        let bar = StorageBar(capacity: 1000, free: 300, storesUsed: 400, reserve: 100, peak: 500, fit: .green)
        #expect(kinds(bar) == [.other, .stores, .free])
        #expect(bar.segments.map(\.bytes) == [300, 400, 300])
        #expect(total(bar) == 1000)
        #expect(!bar.tight)
    }

    @Test func aTightDriveShowsTheExtraRoomAndTheReserve() {
        let bar = StorageBar(capacity: 1000, free: 150, storesUsed: 600, reserve: 100, peak: 700, fit: .amber)
        #expect(bar.tight)
        #expect(kinds(bar) == [.other, .stores, .extra, .reserve])
        #expect(bar.segments.map(\.bytes) == [250, 600, 100, 50])
        #expect(total(bar) == 1000)
    }

    @Test func aPlanThatDoesNotFitShowsThem() {
        let bar = StorageBar(capacity: 1000, free: 200, storesUsed: 500, reserve: 100, peak: 800, fit: .red)
        #expect(bar.tight)
        #expect(kinds(bar).contains(.extra))
        // Never more than the free space, however much the update would want.
        #expect(total(bar) == 1000)
    }

    @Test func aDriveDownIntoItsReserveIsTightEvenIfThePlanLooksFine() {
        let bar = StorageBar(capacity: 1000, free: 80, storesUsed: 100, reserve: 100, peak: 120, fit: .green)
        #expect(bar.tight)
        #expect(total(bar) == 1000)
    }

    @Test func withNoPlanFiguresTheBarStillAddsUpAndInventsNothing() {
        let bar = StorageBar(capacity: 1000, free: 400, storesUsed: 100, reserve: 100, peak: nil, fit: nil)
        #expect(kinds(bar) == [.other, .stores, .free])
        #expect(total(bar) == 1000)
    }

    @Test func aDriveWithNothingStowedHasNoStowedSegment() {
        let bar = StorageBar(capacity: 1000, free: 700, storesUsed: 0, reserve: 100, peak: 0, fit: .green)
        #expect(kinds(bar) == [.other, .free])
    }

    @Test func inconsistentFiguresNeverMakeNegativeParts() {
        // More stowed than the drive says is in use: "everything else" can't go below zero.
        let bar = StorageBar(capacity: 1000, free: 100, storesUsed: 950, reserve: 50, peak: 2000, fit: .red)
        #expect(bar.segments.allSatisfy { $0.bytes > 0 })
        #expect(bar.segments.first { $0.kind == .other } == nil)
    }

    @Test func theKeyIsExactlyWhatTheBarDraws() {
        let bar = StorageBar(capacity: 1000, free: 150, storesUsed: 600, reserve: 100, peak: 700, fit: .amber)
        #expect(bar.legend == bar.segments)
    }

    @Test(arguments: StorageBar.Kind.allCases)
    func everyPartIsNamedAndExplained(kind: StorageBar.Kind) {
        #expect(!kind.label.isEmpty)
        #expect(kind.explanation.hasSuffix("."))
    }

    @Test func theNamesAreAllDifferent() {
        let names = StorageBar.Kind.allCases.map(\.label)
        #expect(Set(names).count == names.count)
    }

    @Test func theSummaryIsPlainWordsForAScreenReader() {
        let roomy = StorageBar(capacity: 1_000_000_000_000, free: 300_000_000_000, storesUsed: 400_000_000_000,
                               reserve: 100_000_000_000, peak: nil, fit: .green)
        #expect(roomy.summary.hasPrefix("Stowed items use "))
        #expect(!roomy.summary.contains("tight"))
        let tight = StorageBar(capacity: 1000, free: 50, storesUsed: 600, reserve: 100, peak: 700, fit: .amber)
        #expect(tight.summary.contains("The drive is tight."))
    }
}
