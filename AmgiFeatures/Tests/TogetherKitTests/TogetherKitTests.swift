import Foundation
import Testing
@testable import TogetherKit

@Suite struct TogetherKitTests {
    @Test func parsesGoTimestamps() throws {
        let micro = try #require(TogetherAPI.parseDate("2026-11-27T11:25:50.062439-06:00"))
        let plain = try #require(TogetherAPI.parseDate("2026-11-27T17:25:50Z"))
        #expect(abs(micro.timeIntervalSince(plain) - 0.062) < 0.001)
        #expect(TogetherAPI.parseDate("not a date") == nil)
    }

    @Test func mapsQueuesToKinds() {
        #expect(ReviewEvent.kind(queue: 0, type: 0) == "new")
        #expect(ReviewEvent.kind(queue: 1, type: 1) == "learning")
        #expect(ReviewEvent.kind(queue: 2, type: 2) == "review")
        #expect(ReviewEvent.kind(queue: 1, type: 3) == "relearning")
        #expect(ReviewEvent.kind(queue: 3, type: 3) == "relearning")
    }

    @Test func studyDayHonorsRollover() {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = .current
        let threeAM = cal.date(from: DateComponents(year: 2026, month: 11, day: 27, hour: 3))!
        let fiveAM = cal.date(from: DateComponents(year: 2026, month: 11, day: 27, hour: 5))!
        #expect(TogetherSettings.studyDay(for: threeAM, rollover: 4) == "2026-11-26")
        #expect(TogetherSettings.studyDay(for: fiveAM, rollover: 4) == "2026-11-27")
    }

    @Test func encodesSnakeCaseForTheServer() throws {
        let e = ReviewEvent(reviewedAt: .now, localDay: "2026-11-27", noteGuid: "g", cardOrd: 1,
                            deckId: 5, rating: 3, kind: "review", durationMs: 4000, intervalDays: 9)
        let enc = JSONEncoder()
        enc.keyEncodingStrategy = .convertToSnakeCase
        let json = String(decoding: try enc.encode(e), as: UTF8.self)
        for key in ["\"note_guid\"", "\"local_day\"", "\"card_ord\"", "\"interval_days\"", "\"duration_ms\"", "\"reviewed_at\""] {
            #expect(json.contains(key))
        }
    }

    @Test func paceSummary() throws {
        let json = #"{"new_per_day":10,"remaining":900,"projected_finish":"2027-02-25","days_to_finish":90,"required_per_day":9.5,"on_track":true,"finished":false}"#
        let dec = JSONDecoder()
        dec.keyDecodingStrategy = .convertFromSnakeCase
        let pace = try dec.decode(DeckPace.self, from: Data(json.utf8))
        #expect(pace.onTrack == true)
        #expect(pace.summary.hasPrefix("~10 new/day · done by"))
        let idle = DeckPace(newPerDay: 0, remaining: 5, projectedFinish: nil, daysToFinish: nil, requiredPerDay: nil, onTrack: nil, finished: false)
        #expect(idle.summary == "No new cards in the last 2 weeks")
    }

    @Test func dayHelpers() throws {
        let d = try #require(TogetherDay.date("2030-01-01T00:00:00Z"))
        #expect(TogetherDay.string(d) == "2030-01-01")
    }

    @Test func updateAvailableNeedsAnInstall() throws {
        let dec = JSONDecoder()
        dec.keyDecodingStrategy = .convertFromSnakeCase
        func deck(_ installed: Int) throws -> GroupDeck {
            let json = #"{"id":"6F9619FF-8B86-D011-B42D-00C04FC964FF","group_id":"6F9619FF-8B86-D011-B42D-00C04FC964FF","name":"Hebrew","description":"","note_count":3,"card_count":6,"package_size":10,"version":2,"my_installed_version":"# + "\(installed)}"
            return try dec.decode(GroupDeck.self, from: Data(json.utf8))
        }
        #expect(try deck(1).updateAvailable)
        #expect(try !deck(2).updateAvailable)
        #expect(try !deck(0).updateAvailable) // never imported: "Import", not "Update"
    }
}
