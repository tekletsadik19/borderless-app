import SwiftUI

private struct AutofocusFieldsKey: EnvironmentKey {
    static let defaultValue = true
}

extension EnvironmentValues {
    /// Whether a screen focuses its first field (and raises the keyboard)
    /// when it appears. Snapshot tests turn this off: a blinking caret makes
    /// image comparison non-deterministic.
    var autofocusFields: Bool {
        get { self[AutofocusFieldsKey.self] }
        set { self[AutofocusFieldsKey.self] = newValue }
    }
}
