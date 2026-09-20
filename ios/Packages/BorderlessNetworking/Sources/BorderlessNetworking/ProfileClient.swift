import Foundation

/// What a regulated money-transfer service must know about a sender.
public struct PersonalDetails: Equatable, Sendable {
    public var firstName: String
    public var lastName: String
    public var birthDay: Int
    public var birthMonth: Int
    public var birthYear: Int
    /// ISO 3166-1 alpha-2 code of the country the sender lives in.
    public var countryCode: String

    public init(firstName: String, lastName: String, birthDay: Int, birthMonth: Int, birthYear: Int, countryCode: String) {
        self.firstName = firstName
        self.lastName = lastName
        self.birthDay = birthDay
        self.birthMonth = birthMonth
        self.birthYear = birthYear
        self.countryCode = countryCode
    }

    public static let minimumAge = 18

    /// The date of birth if it is a real calendar date, else nil.
    public func birthDate(calendar: Calendar = Calendar(identifier: .gregorian)) -> Date? {
        var parts = DateComponents(year: birthYear, month: birthMonth, day: birthDay)
        parts.calendar = calendar
        guard let date = calendar.date(from: parts) else { return nil }
        // `date(from:)` rolls 31 Feb over to March, so reject any that changed.
        let back = calendar.dateComponents([.year, .month, .day], from: date)
        return back.year == birthYear && back.month == birthMonth && back.day == birthDay ? date : nil
    }

    public func age(on now: Date, calendar: Calendar = Calendar(identifier: .gregorian)) -> Int? {
        guard let birth = birthDate(calendar: calendar), birth <= now else { return nil }
        return calendar.dateComponents([.year], from: birth, to: now).year
    }

    public func isAdult(on now: Date, calendar: Calendar = Calendar(identifier: .gregorian)) -> Bool {
        guard let age = age(on: now, calendar: calendar) else { return false }
        return age >= Self.minimumAge && age <= 120
    }

    public var hasNames: Bool {
        !firstName.trimmingCharacters(in: .whitespaces).isEmpty && !lastName.trimmingCharacters(in: .whitespaces).isEmpty
    }
}

public enum ProfileError: Error, Equatable, Sendable { case network }

public protocol ProfileClient: Sendable {
    func save(_ details: PersonalDetails) async throws
}

/// Accepts everything; the real client posts to the profile service once it exists.
public struct StubProfileClient: ProfileClient {
    private let latency: Duration
    public init(latency: Duration = .milliseconds(300)) { self.latency = latency }
    public func save(_ details: PersonalDetails) async throws { try await Task.sleep(for: latency) }
}
