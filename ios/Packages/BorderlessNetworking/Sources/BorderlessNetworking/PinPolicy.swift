/// Client-side mirror of the server's PIN rule (identity-auth
/// `internal/pin`): exactly six digits, not all the same, no ascending
/// or descending run. The server is authoritative; this exists so the
/// user gets instant feedback instead of a round trip.
public enum PinPolicy {
    public static let length = 6

    public static func isAcceptable(_ pin: String) -> Bool {
        let digits = pin.compactMap(\.wholeNumberValue)
        guard digits.count == length, pin.allSatisfy(\.isASCII) else { return false }
        if Set(digits).count == 1 { return false }
        let steps = zip(digits, digits.dropFirst()).map { $1 - $0 }
        if steps.allSatisfy({ $0 == 1 }) || steps.allSatisfy({ $0 == -1 }) { return false }
        return true
    }
}
