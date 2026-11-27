//
//  TogetherModels.swift
//  TogetherKit
//
//  Wire types for the Together API (server/). JSON is snake_case on the wire;
//  `TogetherAPI` converts keys, so these use Swift names.
//

package import Foundation

package struct TogetherUser: Codable, Sendable, Equatable, Identifiable {
    package var id: UUID
    package var displayName: String
    package var emoji: String
    package var timezone: String
    package var dayRolloverHour: Int
    package var shareStruggles: Bool?
}

package struct SignInResponse: Codable, Sendable {
    package var token: String
    package var user: TogetherUser
    package var isNew: Bool
}

package struct GroupSummaryRow: Codable, Sendable, Identifiable, Hashable {
    package var id: UUID
    package var name: String
    package var emoji: String
    package var inviteCode: String
    package var role: String
    package var memberCount: Int
}

package struct GroupMember: Codable, Sendable, Identifiable, Hashable {
    package var id: UUID
    package var displayName: String
    package var emoji: String
    package var role: String
}

package struct GroupDetail: Codable, Sendable, Identifiable {
    package var id: UUID
    package var name: String
    package var emoji: String
    package var ownerId: UUID
    package var inviteCode: String
    package var myRole: String
    package var members: [GroupMember]

    package var isOwner: Bool { myRole == "owner" }
}

package struct TodayStatus: Codable, Sendable, Hashable {
    package var day: String
    package var studied: Bool
    package var cleared: Bool
    package var reviews: Int
    package var remainingDue: Int?
}

package struct LeaderboardEntry: Codable, Sendable, Identifiable, Hashable {
    package var rank: Int
    package var userId: UUID
    package var displayName: String
    package var emoji: String
    package var reviews: Int
    package var studyMinutes: Int
    package var daysStudied: Int
    package var daysCleared: Int
    package var retention: Double?
    package var streak: Int
    package var today: TodayStatus

    package var id: UUID { userId }
}

package struct Leaderboard: Codable, Sendable {
    package var period: String
    package var metric: String
    package var from: String
    package var to: String
    package var entries: [LeaderboardEntry]
}

package enum LeaderboardPeriod: String, CaseIterable, Sendable { case week, month, all }

package enum LeaderboardMetric: String, CaseIterable, Sendable {
    case consistency, reviews, time, streak, retention

    package var title: String {
        switch self {
        case .consistency: "Days cleared"
        case .reviews: "Reviews"
        case .time: "Time"
        case .streak: "Streak"
        case .retention: "Retention"
        }
    }
}

package struct MyStats: Codable, Sendable {
    package var today: TodayStatus
    package var currentStreak: Int
    package var longestStreak: Int
}

package struct MemberToday: Codable, Sendable, Identifiable, Hashable {
    package var userId: UUID
    package var displayName: String
    package var emoji: String
    package var studied: Bool
    package var cleared: Bool
    package var reviews: Int
    package var remainingDue: Int?
    package var streak: Int

    package var id: UUID { userId }
}

package struct WeeklyGoal: Codable, Sendable, Hashable {
    package var target: Int?
    package var done: Int
    package var weekStart: String
    package var weekEnd: String
}

package struct GroupToday: Codable, Sendable {
    package var groupStreak: Int
    package var studiedToday: Int
    package var members: [MemberToday]
    package var goal: WeeklyGoal
}

package struct FeedPerson: Codable, Sendable, Hashable {
    package var id: UUID
    package var displayName: String
    package var emoji: String
}

package struct FeedItem: Codable, Sendable, Identifiable, Hashable {
    package var id: Int64
    package var kind: String
    package var createdAt: Date
    package var actor: FeedPerson?
    package var target: FeedPerson?
    package var data: [String: JSONValue]?
}

/// Just enough JSON to read feed details (`emoji`, `days`, `name`, ...).
package enum JSONValue: Codable, Sendable, Hashable {
    case string(String), number(Double), bool(Bool), null

    package init(from decoder: any Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else { self = .null } // nested objects aren't needed by the app
    }

    package func encode(to encoder: any Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .string(let s): try c.encode(s)
        case .number(let n): try c.encode(n)
        case .bool(let b): try c.encode(b)
        case .null: try c.encodeNil()
        }
    }

    package var string: String? { if case .string(let s) = self { s } else { nil } }
    package var int: Int? { if case .number(let n) = self { Int(n) } else { nil } }
}

package struct GroupDeck: Codable, Sendable, Identifiable, Hashable {
    package var id: UUID
    package var groupId: UUID
    package var name: String
    package var description: String
    package var noteCount: Int
    package var cardCount: Int
    package var packageSize: Int64?
    package var version: Int
    package var mySeenCards: Int?
}

package struct DeckMemberProgress: Codable, Sendable, Identifiable, Hashable {
    package var userId: UUID
    package var displayName: String
    package var emoji: String
    package var seen: Int
    package var learning: Int
    package var young: Int
    package var mature: Int
    package var unseen: Int
    package var reviews7d: Int
    package var agains7d: Int
    package var started: Bool

    package var id: UUID { userId }
}

package struct GroupDeckDetail: Codable, Sendable {
    package var id: UUID
    package var groupId: UUID
    package var name: String
    package var description: String
    package var noteCount: Int
    package var cardCount: Int
    package var version: Int
    package var hasPackage: Bool
    package var canEdit: Bool
    package var members: [DeckMemberProgress]
}

package struct WordPerson: Codable, Sendable, Hashable, Identifiable {
    package var userId: UUID
    package var displayName: String
    package var emoji: String
    package var id: UUID { userId }
}

package struct HardWord: Codable, Sendable, Identifiable, Hashable {
    package var noteGuid: String
    package var label: String
    package var agains: Int
    package var struggling: [WordPerson]
    package var strong: [WordPerson]
    package var id: String { noteGuid }
}

package struct Struggle: Codable, Sendable, Identifiable, Hashable {
    package var noteGuid: String
    package var label: String
    package var agains: Int
    package var lapses: Int
    package var intervalDays: Int
    package var strong: [WordPerson]
    package var id: String { noteGuid }
}

package struct NotificationPrefs: Codable, Sendable, Equatable {
    package var remindersEnabled: Bool?
    package var reminderTime: String?
    package var quietStart: String?
    package var quietEnd: String?
    package var nudges: Bool?
    package var cheers: Bool?
    package var groupUpdates: Bool?
    package var weeklyRecap: Bool?

    package init(
        remindersEnabled: Bool? = nil, reminderTime: String? = nil, quietStart: String? = nil,
        quietEnd: String? = nil, nudges: Bool? = nil, cheers: Bool? = nil,
        groupUpdates: Bool? = nil, weeklyRecap: Bool? = nil
    ) {
        self.remindersEnabled = remindersEnabled; self.reminderTime = reminderTime
        self.quietStart = quietStart; self.quietEnd = quietEnd; self.nudges = nudges
        self.cheers = cheers; self.groupUpdates = groupUpdates; self.weeklyRecap = weeklyRecap
    }
}

/// One answer, as uploaded to POST /v1/reviews.
package struct ReviewEvent: Codable, Sendable, Hashable {
    package var id: UUID
    package var reviewedAt: Date
    package var localDay: String
    package var noteGuid: String
    package var cardOrd: Int
    package var deckId: Int64
    package var rating: Int
    package var kind: String
    package var durationMs: Int
    package var intervalDays: Int

    package init(
        id: UUID = UUID(), reviewedAt: Date, localDay: String, noteGuid: String, cardOrd: Int,
        deckId: Int64, rating: Int, kind: String, durationMs: Int, intervalDays: Int
    ) {
        self.id = id; self.reviewedAt = reviewedAt; self.localDay = localDay; self.noteGuid = noteGuid
        self.cardOrd = cardOrd; self.deckId = deckId; self.rating = rating; self.kind = kind
        self.durationMs = durationMs; self.intervalDays = intervalDays
    }
}

package struct DayStatus: Codable, Sendable, Hashable {
    package var localDay: String
    package var remainingDue: Int
}

package struct ReviewBatch: Codable, Sendable {
    package var events: [ReviewEvent]
    package var undone: [UUID]
    package var day: DayStatus?
}

package struct ReviewUploadResult: Codable, Sendable {
    package var accepted: Int
    package var duplicates: Int
    package var undone: Int
}

/// A deck's note list entry, sent when sharing a deck.
package struct DeckNote: Codable, Sendable {
    package var guid: String
    package var label: String
    package var cards: Int

    package init(guid: String, label: String, cards: Int) {
        self.guid = guid; self.label = label; self.cards = cards
    }
}

package enum CheerEmoji: String, CaseIterable, Sendable {
    case fire = "🔥", clap = "👏", muscle = "💪", party = "🎉", star = "⭐", heart = "❤️"
}
