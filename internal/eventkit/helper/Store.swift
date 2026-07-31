import EventKit
import Foundation

/// Store is every operation this helper performs against EventKit.
struct Store {
    let store: EKEventStore

    // MARK: Lists

    func lists() -> Payload {
        .lists(store.calendars(for: .reminder).map { ListDTO(id: $0.calendarIdentifier, name: $0.title) })
    }

    func createList(name: String?) throws -> Payload {
        guard let name, !name.trimmingCharacters(in: .whitespaces).isEmpty else {
            throw Failure.invalid("create_list needs a name")
        }
        guard let source = store.defaultCalendarForNewReminders()?.source ?? firstWritableSource() else {
            throw Failure.invalid("no account is available to hold a new list")
        }

        let calendar = EKCalendar(for: .reminder, eventStore: store)
        calendar.title = name
        calendar.source = source
        try save { try store.saveCalendar(calendar, commit: true) }

        return .list(ListDTO(id: calendar.calendarIdentifier, name: calendar.title))
    }

    func updateList(id: String?, name: String?) throws -> Payload {
        let calendar = try list(withID: id)
        guard let name, !name.trimmingCharacters(in: .whitespaces).isEmpty else {
            throw Failure.invalid("update_list needs a name")
        }

        calendar.title = name
        try save { try store.saveCalendar(calendar, commit: true) }

        return .list(ListDTO(id: calendar.calendarIdentifier, name: calendar.title))
    }

    func deleteList(id: String?) throws {
        let calendar = try list(withID: id)
        try save { try store.removeCalendar(calendar, commit: true) }
    }

    // MARK: Reminders

    func listReminders(args: Args) throws -> Payload {
        let calendars: [EKCalendar]
        if let name = args.listName, !name.isEmpty {
            calendars = [try list(named: name)]
        } else {
            calendars = store.calendars(for: .reminder)
        }

        let includeCompleted = args.includeCompleted ?? false
        let limit = args.limit ?? 100

        var found: [ReminderDTO] = []
        for calendar in calendars {
            for reminder in fetch(in: calendar) where includeCompleted || !reminder.isCompleted {
                if found.count >= limit { return .reminders(found) }
                found.append(describe(reminder))
            }
        }

        return .reminders(found)
    }

    func createReminder(args: Args) throws -> Payload {
        guard let name = args.name, !name.trimmingCharacters(in: .whitespaces).isEmpty else {
            throw Failure.invalid("create_reminder needs a name")
        }

        let calendar: EKCalendar
        if let listName = args.listName, !listName.isEmpty {
            calendar = try list(named: listName)
        } else if let fallback = store.defaultCalendarForNewReminders() {
            calendar = fallback
        } else {
            throw Failure.invalid("no default reminders list is set; pass list_name")
        }

        let reminder = EKReminder(eventStore: store)
        reminder.calendar = calendar
        reminder.title = name
        reminder.notes = args.notes
        reminder.priority = args.priority ?? 0
        if let due = args.dueDate {
            reminder.dueDateComponents = try components(from: due)
        }
        if case .some(.some(let rule)) = args.recurrence {
            reminder.addRecurrenceRule(try recurrenceRule(from: rule))
        }

        try save { try store.save(reminder, commit: true) }

        return .reminder(describe(reminder))
    }

    func updateReminder(args: Args) throws -> Payload {
        let reminder = try self.reminder(withID: args.id)

        if let name = args.name { reminder.title = name }
        if let notes = args.notes { reminder.notes = notes.isEmpty ? nil : notes }
        if let priority = args.priority { reminder.priority = priority }
        if let due = args.dueDate { reminder.dueDateComponents = try components(from: due) }
        if let completed = args.completed { reminder.isCompleted = completed }

        switch args.recurrence {
        case .none:
            break
        case .some(.none):
            for rule in reminder.recurrenceRules ?? [] { reminder.removeRecurrenceRule(rule) }
        case .some(.some(let rule)):
            for existing in reminder.recurrenceRules ?? [] { reminder.removeRecurrenceRule(existing) }
            reminder.addRecurrenceRule(try recurrenceRule(from: rule))
        }

        try save { try store.save(reminder, commit: true) }

        return .reminder(describe(reminder))
    }

    func deleteReminder(id: String?) throws {
        let reminder = try self.reminder(withID: id)
        try save { try store.remove(reminder, commit: true) }
    }

    // MARK: Lookups

    private func firstWritableSource() -> EKSource? {
        store.sources.first { source in
            !source.calendars(for: .reminder).isEmpty
        }
    }

    private func list(withID id: String?) throws -> EKCalendar {
        guard let id, !id.isEmpty else {
            throw Failure.invalid("this operation needs a list id")
        }
        guard let calendar = store.calendar(withIdentifier: id), calendar.allowedEntityTypes.contains(.reminder) else {
            throw Failure(kind: "list_not_found", message: "no reminders list with id \(id)")
        }

        return calendar
    }

    private func list(named name: String) throws -> EKCalendar {
        guard let calendar = store.calendars(for: .reminder).first(where: { $0.title == name }) else {
            throw Failure.listNotFound(name)
        }

        return calendar
    }

    private func reminder(withID id: String?) throws -> EKReminder {
        guard let id, !id.isEmpty else {
            throw Failure.invalid("this operation needs a reminder id")
        }
        guard let reminder = store.calendarItem(withIdentifier: id) as? EKReminder else {
            throw Failure.reminderNotFound(id)
        }

        return reminder
    }

    /// fetchReminders is asynchronous with no synchronous counterpart, so the
    /// one-shot helper waits for it rather than restructuring around a run loop.
    private func fetch(in calendar: EKCalendar) -> [EKReminder] {
        var found: [EKReminder] = []
        let done = DispatchSemaphore(value: 0)
        store.fetchReminders(matching: store.predicateForReminders(in: [calendar])) { reminders in
            found = reminders ?? []
            done.signal()
        }
        done.wait()

        return found
    }

    private func save(_ body: () throws -> Void) throws {
        do {
            try body()
        } catch let error as EKError where error.code == .calendarReadOnly {
            throw Failure(kind: "invalid_request", message: "that list is read-only")
        } catch {
            throw Failure(kind: "invalid_request", message: error.localizedDescription)
        }
    }

    // MARK: Mapping

    private func describe(_ reminder: EKReminder) -> ReminderDTO {
        ReminderDTO(
            id: reminder.calendarItemIdentifier,
            name: reminder.title ?? "",
            notes: reminder.notes ?? "",
            listName: reminder.calendar?.title ?? "",
            dueDate: reminder.dueDateComponents.flatMap(Self.format) ?? "",
            priority: reminder.priority,
            completed: reminder.isCompleted,
            recurrence: reminder.recurrenceRules?.first.map(Self.describe)
        )
    }

    private static func format(_ components: DateComponents) -> String? {
        Calendar.current.date(from: components).map { isoFormatter.string(from: $0) }
    }

    private func components(from text: String) throws -> DateComponents {
        guard let date = Self.parse(text) else {
            throw Failure.invalid("cannot read the date \(text); use RFC 3339 such as 2026-08-15T09:30:00")
        }

        return Calendar.current.dateComponents(
            [.year, .month, .day, .hour, .minute, .second],
            from: date
        )
    }

    /// Accepts an offset timestamp, a local wall-clock timestamp, or a bare date.
    private static func parse(_ text: String) -> Date? {
        if let date = isoFormatter.date(from: text) { return date }
        if let date = isoFormatterNoOffset.date(from: text) { return date }

        return dateOnlyFormatter.date(from: text)
    }

    private func recurrenceRule(from dto: RecurrenceDTO) throws -> EKRecurrenceRule {
        let frequency: EKRecurrenceFrequency
        switch dto.frequency {
        case "daily": frequency = .daily
        case "weekly": frequency = .weekly
        case "monthly": frequency = .monthly
        case "yearly": frequency = .yearly
        default: throw Failure.invalid("unknown recurrence frequency \(dto.frequency)")
        }

        var days: [EKRecurrenceDayOfWeek]?
        if let named = dto.daysOfWeek, !named.isEmpty {
            days = try named.map { name in
                guard let weekday = Self.weekdays[name] else {
                    throw Failure.invalid("unknown weekday \(name)")
                }
                return EKRecurrenceDayOfWeek(weekday)
            }
        }

        var end: EKRecurrenceEnd?
        if let bound = dto.end {
            if let count = bound.afterOccurrences, count > 0 {
                end = EKRecurrenceEnd(occurrenceCount: count)
            } else if let until = bound.until, let date = Self.parse(until) {
                end = EKRecurrenceEnd(end: date)
            } else {
                throw Failure.invalid("recurrence end needs after_occurrences or a readable until date")
            }
        }

        return EKRecurrenceRule(
            recurrenceWith: frequency,
            interval: max(dto.interval ?? 1, 1),
            daysOfTheWeek: days,
            daysOfTheMonth: nil,
            monthsOfTheYear: nil,
            weeksOfTheYear: nil,
            daysOfTheYear: nil,
            setPositions: nil,
            end: end
        )
    }

    private static func describe(_ rule: EKRecurrenceRule) -> RecurrenceDTO {
        let frequency: String
        switch rule.frequency {
        case .daily: frequency = "daily"
        case .weekly: frequency = "weekly"
        case .monthly: frequency = "monthly"
        case .yearly: frequency = "yearly"
        @unknown default: frequency = "unknown"
        }

        var dto = RecurrenceDTO(frequency: frequency, interval: rule.interval)
        dto.daysOfWeek = rule.daysOfTheWeek?.compactMap { day in
            weekdays.first { $0.value == day.dayOfTheWeek }?.key
        }

        if let end = rule.recurrenceEnd {
            dto.end = end.occurrenceCount > 0
                ? RecurrenceEndDTO(afterOccurrences: end.occurrenceCount, until: nil)
                : RecurrenceEndDTO(afterOccurrences: nil, until: end.endDate.map { isoFormatter.string(from: $0) })
        }

        // A rule using anything this schema cannot describe is reported rather
        // than silently flattened, so a caller is never told a repeating
        // reminder does not repeat.
        if rule.daysOfTheMonth != nil || rule.monthsOfTheYear != nil || rule.weeksOfTheYear != nil
            || rule.daysOfTheYear != nil || rule.setPositions != nil || frequency == "unknown" {
            dto.unsupported = rrule(from: rule)
        }

        return dto
    }

    /// EKRecurrenceRule exposes no RRULE property, but its description embeds
    /// one, which is the only way to hand back a rule this schema cannot model.
    private static func rrule(from rule: EKRecurrenceRule) -> String {
        let text = rule.description
        guard let start = text.range(of: "RRULE ") else { return text }

        return String(text[start.upperBound...]).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private static let weekdays: [String: EKWeekday] = [
        "monday": .monday, "tuesday": .tuesday, "wednesday": .wednesday,
        "thursday": .thursday, "friday": .friday, "saturday": .saturday, "sunday": .sunday,
    ]
}

/// Emits local offsets rather than UTC, so a returned due date reads the way
/// Reminders.app displays it. Parsing honours whatever offset the input carries.
private let isoFormatter: ISO8601DateFormatter = {
    let formatter = ISO8601DateFormatter()
    formatter.formatOptions = [.withInternetDateTime]
    formatter.timeZone = .current
    return formatter
}()

private let isoFormatterNoOffset: DateFormatter = {
    let formatter = DateFormatter()
    formatter.dateFormat = "yyyy-MM-dd'T'HH:mm:ss"
    formatter.timeZone = .current
    return formatter
}()

private let dateOnlyFormatter: DateFormatter = {
    let formatter = DateFormatter()
    formatter.dateFormat = "yyyy-MM-dd"
    formatter.timeZone = .current
    return formatter
}()
