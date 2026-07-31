import Foundation

// Wire types shared with the Go side. Keys are snake_case to match the JSON the
// server sends and the MCP tool schemas it derives.

struct Request: Decodable {
    let op: String
    let args: Args?
}

/// Args carries every operation's arguments. An absent key means "leave this
/// alone", which is why the fields are optional rather than defaulted.
struct Args: Decodable {
    var id: String?
    var name: String?
    var listName: String?
    var notes: String?
    var dueDate: String?
    var priority: Int?
    var completed: Bool?
    var includeCompleted: Bool?
    var limit: Int?

    /// Nested optional so the three cases stay distinct: absent leaves any rule
    /// alone, an explicit null removes it, and a value replaces it.
    var recurrence: RecurrenceDTO??

    enum CodingKeys: String, CodingKey {
        case id, name, notes, priority, completed, limit, recurrence
        case listName = "list_name"
        case dueDate = "due_date"
        case includeCompleted = "include_completed"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name)
        listName = try c.decodeIfPresent(String.self, forKey: .listName)
        notes = try c.decodeIfPresent(String.self, forKey: .notes)
        dueDate = try c.decodeIfPresent(String.self, forKey: .dueDate)
        priority = try c.decodeIfPresent(Int.self, forKey: .priority)
        completed = try c.decodeIfPresent(Bool.self, forKey: .completed)
        includeCompleted = try c.decodeIfPresent(Bool.self, forKey: .includeCompleted)
        limit = try c.decodeIfPresent(Int.self, forKey: .limit)

        if c.contains(.recurrence) {
            recurrence = try c.decodeNil(forKey: .recurrence)
                ? .some(nil)
                : .some(try c.decode(RecurrenceDTO.self, forKey: .recurrence))
        }
    }
}

struct RecurrenceEndDTO: Codable {
    var afterOccurrences: Int?
    var until: String?

    enum CodingKeys: String, CodingKey {
        case afterOccurrences = "after_occurrences"
        case until
    }
}

struct RecurrenceDTO: Codable {
    var frequency: String
    var interval: Int?
    var daysOfWeek: [String]?
    var end: RecurrenceEndDTO?
    var unsupported: String?

    enum CodingKeys: String, CodingKey {
        case frequency, interval, end, unsupported
        case daysOfWeek = "days_of_week"
    }
}

struct ReminderDTO: Encodable {
    var id: String
    var name: String
    var notes: String
    var listName: String
    var dueDate: String
    var priority: Int
    var completed: Bool
    var recurrence: RecurrenceDTO?

    enum CodingKeys: String, CodingKey {
        case id, name, notes, priority, completed, recurrence
        case listName = "list_name"
        case dueDate = "due_date"
    }
}

struct ListDTO: Encodable {
    var id: String
    var name: String
}

struct Failure: Error, Encodable {
    let kind: String
    let message: String

    static func invalid(_ message: String) -> Failure {
        Failure(kind: "invalid_request", message: message)
    }

    static func listNotFound(_ name: String) -> Failure {
        Failure(kind: "list_not_found", message: "no reminders list named \(name)")
    }

    static func reminderNotFound(_ id: String) -> Failure {
        Failure(kind: "reminder_not_found", message: "no reminder with id \(id)")
    }

    static let permissionDenied = Failure(
        kind: "permission_denied",
        message: "access to Reminders was denied"
    )
}

/// Payload is whatever an operation returns. Operations that return nothing
/// leave Response.data nil instead of adding an empty case here.
enum Payload: Encodable {
    case reminder(ReminderDTO)
    case reminders([ReminderDTO])
    case list(ListDTO)
    case lists([ListDTO])

    func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .reminder(let value): try container.encode(value)
        case .reminders(let value): try container.encode(value)
        case .list(let value): try container.encode(value)
        case .lists(let value): try container.encode(value)
        }
    }
}

struct Response: Encodable {
    var ok: Bool
    var data: Payload?
    var error: Failure?

    static func success(_ data: Payload?) -> Response {
        Response(ok: true, data: data, error: nil)
    }

    static func failure(_ error: Failure) -> Response {
        Response(ok: false, data: nil, error: error)
    }
}
