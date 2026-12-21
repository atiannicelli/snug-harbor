import Foundation
import HarborAPI
import HarborKit
import Testing

@Suite struct StorageBarTests {
    private typealias Part = StorageBar.Part

    private func total(_ bar: StorageBar) -> Int64 { bar.segments.reduce(0) { $0 + $1.bytes } }
    private func parts(_ bar: StorageBar) -> [Part] { bar.segments.map(\.part) }
    private func bytes(_ bar: StorageBar, _ part: Part) -> Int64 { bar.segments.first { $0.part == part }?.bytes ?? 0 }

    private func category(_ category: Schemas.CatalogCategory, _ bytes: Int64) -> Schemas.CategoryBytes {
        .init(category: category, bytes: bytes, count: 1)
    }

    private func holding(_ kind: Schemas.DockHolding.KindPayload, _ bytes: Int64) -> Schemas.DockHolding {
        .init(kind: kind, bytes: bytes)
    }

    // MARK: The stowed items, by type

    @Test func theStowedItemsAreSplitByTypeLargestFirst() {
        let bar = StorageBar(
            capacity: 1000, free: 300, storesUsed: 400, reserve: 100, peak: nil, fit: .green,
            categories: [category(.books, 50), category(.maps, 250), category(.medical, 100)])
        #expect(parts(bar) == [.other, .stowed(.maps), .stowed(.medical), .stowed(.books), .free])
        #expect(bar.segments.map(\.bytes) == [300, 250, 100, 50, 300])
        #expect(total(bar) == 1000)
    }

    @Test func theTypesAlwaysAddUpToTheStowedTotal() {
        // Odd sizes that don't divide evenly: the parts are rounded down and the largest takes what is left.
        let bar = StorageBar(
            capacity: 10_000, free: 5000, storesUsed: 1000, reserve: 100, peak: nil, fit: .green,
            categories: [category(.maps, 7), category(.books, 3), category(.medical, 3)])
        let stowed = bar.segments.filter { $0.part.isStowed }
        #expect(stowed.reduce(0) { $0 + $1.bytes } == 1000)
        #expect(total(bar) == 10_000)
    }

    @Test func aBreakdownThatDisagreesWithTheTotalIsScaledToIt() {
        // The stow plan's per-type sizes can differ from the recorded total; the total sets the size, they the shares.
        let bar = StorageBar(
            capacity: 1000, free: 500, storesUsed: 200, reserve: 50, peak: nil, fit: .green,
            categories: [category(.maps, 600), category(.books, 200)])
        #expect(bytes(bar, .stowed(.maps)) == 150)
        #expect(bytes(bar, .stowed(.books)) == 50)
        #expect(total(bar) == 1000)
    }

    @Test func withNoBreakdownTheStowedItemsAreOnePart() {
        let bar = StorageBar(capacity: 1000, free: 700, storesUsed: 100, reserve: 50, peak: nil, fit: .green)
        #expect(parts(bar) == [.other, .stowedUnsorted, .free])
        #expect(bytes(bar, .stowedUnsorted) == 100)
    }

    @Test func everythingSnugHarborKeepsIsTallAndTheRestIsNot() {
        let bar = StorageBar(
            capacity: 1000, free: 300, storesUsed: 300, reserve: 100, peak: nil, fit: .green,
            categories: [category(.maps, 300)], holdings: [holding(.media, 100), holding(.photos, 50)])
        #expect(parts(bar) == [.other, .photos, .media, .stowed(.maps), .free])
        for segment in bar.segments {
            let ours = segment.part == .photos || segment.part == .media || segment.part.isStowed
            #expect(segment.isTall == ours, "\(segment.part)")
        }
        #expect(!bar.segments.first { $0.part == .other }!.isTall)
        #expect(!bar.segments.first { $0.part == .free }!.isTall)
    }

    @Test func photosMediaAndTheStowedItemsFormOneUnbrokenBlock() {
        // The bar draws neighbouring tall parts as one block, so the tall parts must sit side by side.
        let bar = StorageBar(
            capacity: 1000, free: 200, storesUsed: 300, reserve: 100, peak: 450, fit: .amber,
            categories: [category(.maps, 200), category(.books, 100)], holdings: [holding(.media, 150), holding(.photos, 50)])
        let tall = bar.segments.map(\.isTall)
        let first = tall.firstIndex(of: true)!
        let last = tall.lastIndex(of: true)!
        #expect(tall[first...last].allSatisfy { $0 }, "a thin part is in the middle of the tall block: \(parts(bar))")
    }

    @Test func theTallPartsAreSnugHarborsDataAndNothingElse() {
        for part in [Part.photos, .media, .stowedUnsorted, .stowed(.maps), .stowed(.ai)] {
            #expect(part.isSnugHarborData, "\(part)")
        }
        for part in [Part.other, .extra, .free, .reserve] {
            #expect(!part.isSnugHarborData, "\(part)")
        }
    }

    // MARK: Photos and media

    @Test func photosAndMediaComeOutOfEverythingElse() {
        // The Disko case from the mini: 283 GB stowed, 258 GB "other" that was really the media folder.
        let bar = StorageBar(
            capacity: 1000, free: 458, storesUsed: 283, reserve: 100, peak: nil, fit: .green,
            categories: [category(.maps, 283)], holdings: [holding(.media, 250), holding(.photos, 5)])
        #expect(bytes(bar, .media) == 250)
        #expect(bytes(bar, .photos) == 5)
        #expect(bytes(bar, .other) == 1000 - 458 - 283 - 250 - 5)
        #expect(total(bar) == 1000)
    }

    @Test func aHoldingLargerThanTheRoomIsCappedSoThePartsNeverExceedTheDrive() {
        let bar = StorageBar(
            capacity: 1000, free: 400, storesUsed: 300, reserve: 100, peak: nil, fit: .green,
            holdings: [holding(.media, 900), holding(.photos, 900)])
        // Only 300 is in use outside the stowed items.
        #expect(bytes(bar, .photos) + bytes(bar, .media) == 300)
        #expect(bytes(bar, .other) == 0)
        #expect(total(bar) == 1000)
    }

    @Test func noHoldingsMeansEverythingElseIsAllOfIt() {
        let bar = StorageBar(capacity: 1000, free: 400, storesUsed: 100, reserve: 50, peak: nil, fit: .green)
        #expect(bytes(bar, .other) == 500)
        #expect(bytes(bar, .photos) == 0)
        #expect(bytes(bar, .media) == 0)
    }

    @Test func holdingsOfTheSameKindAreAdded() {
        let bar = StorageBar(
            capacity: 1000, free: 400, storesUsed: 100, reserve: 50, peak: nil, fit: .green,
            holdings: [holding(.media, 30), holding(.media, 20)])
        #expect(bytes(bar, .media) == 50)
    }

    // MARK: Tight drives

    @Test func aTightDriveShowsTheExtraRoomAndTheReserve() {
        let bar = StorageBar(
            capacity: 1000, free: 150, storesUsed: 600, reserve: 100, peak: 700, fit: .amber,
            categories: [category(.maps, 600)])
        #expect(bar.tight)
        #expect(parts(bar) == [.other, .stowed(.maps), .extra, .reserve])
        #expect(bar.segments.map(\.bytes) == [250, 600, 100, 50])
        #expect(total(bar) == 1000)
    }

    @Test func aRoomyDriveHidesThem() {
        let bar = StorageBar(capacity: 1000, free: 300, storesUsed: 400, reserve: 100, peak: 500, fit: .green)
        #expect(!bar.tight)
        #expect(!parts(bar).contains(.extra))
        #expect(!parts(bar).contains(.reserve))
    }

    @Test func aDriveDownIntoItsReserveIsTightEvenIfThePlanLooksFine() {
        let bar = StorageBar(capacity: 1000, free: 80, storesUsed: 100, reserve: 100, peak: 120, fit: .green)
        #expect(bar.tight)
        #expect(total(bar) == 1000)
    }

    @Test func inconsistentFiguresNeverMakeNegativeParts() {
        let bar = StorageBar(
            capacity: 1000, free: 100, storesUsed: 950, reserve: 50, peak: 2000, fit: .red,
            categories: [category(.maps, 950)], holdings: [holding(.media, 500)])
        #expect(bar.segments.allSatisfy { $0.bytes > 0 })
        #expect(total(bar) <= 1000)
    }

    @Test func aDriveWithNothingStowedHasNoStowedParts() {
        let bar = StorageBar(capacity: 1000, free: 700, storesUsed: 0, reserve: 100, peak: 0, fit: .green)
        #expect(parts(bar) == [.other, .free])
    }

    // MARK: The key

    @Test func theKeyIsExactlyWhatTheBarDraws() {
        let bar = StorageBar(
            capacity: 1000, free: 150, storesUsed: 600, reserve: 100, peak: 700, fit: .amber,
            categories: [category(.maps, 400), category(.books, 200)], holdings: [holding(.photos, 50)])
        #expect(bar.legend == bar.segments)
    }

    @Test func everyPartIsNamedSymbolisedAndExplained() {
        let all: [Part] = [.other, .photos, .media, .stowedUnsorted, .extra, .free, .reserve]
            + Schemas.CatalogCategory.allCases.map { .stowed($0) }
        for part in all {
            #expect(!part.label.isEmpty)
            #expect(!part.symbol.isEmpty)
            #expect(part.explanation.hasSuffix("."))
        }
    }

    @Test func eachStowedTypeLooksTheWayItDoesInTheManifest() {
        for category in Schemas.CatalogCategory.allCases {
            #expect(Part.stowed(category).label == Format.category(category))
            #expect(Part.stowed(category).symbol == Format.categorySymbol(category))
        }
    }

    @Test func photosAndMediaUseTheSymbolsOfTheirPages() {
        #expect(Part.photos.symbol == "photo.on.rectangle")
        #expect(Part.media.symbol == "play.rectangle.on.rectangle")
    }

    @Test func theNonStowedPartsAreNamedDifferentlyFromEachOther() {
        let names = [Part.other, .photos, .media, .stowedUnsorted, .extra, .free, .reserve].map(\.label)
        #expect(Set(names).count == names.count)
    }

    @Test func theSummaryIsPlainWordsForAScreenReader() {
        let roomy = StorageBar(
            capacity: 1_000_000_000_000, free: 300_000_000_000, storesUsed: 400_000_000_000, reserve: 100_000_000_000,
            peak: nil, fit: .green, holdings: [holding(.media, 200_000_000_000)])
        #expect(roomy.summary.hasPrefix("Stowed items use "))
        #expect(roomy.summary.contains("Media files"))
        #expect(!roomy.summary.contains("tight"))
        let tight = StorageBar(capacity: 1000, free: 50, storesUsed: 600, reserve: 100, peak: 700, fit: .amber)
        #expect(tight.summary.contains("The drive is tight."))
    }
}
