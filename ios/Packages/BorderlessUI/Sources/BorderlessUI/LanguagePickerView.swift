import SwiftUI

/// One selectable language. `nativeName` is always shown in its own
/// script, regardless of the app's current language, so a user who
/// cannot read the current UI can still find theirs.
public struct LanguageOption: Identifiable, Equatable, Sendable {
    public let id: String
    public let nativeName: String
    public let englishName: String

    public init(id: String, nativeName: String, englishName: String) {
        self.id = id
        self.nativeName = nativeName
        self.englishName = englishName
    }
}

/// The language list. Purely data-driven so it can be snapshot-tested in
/// every language without any app state.
public struct LanguagePickerView: View {
    private let options: [LanguageOption]
    private let selection: String?
    private let onSelect: (LanguageOption) -> Void

    public init(options: [LanguageOption], selection: String?, onSelect: @escaping (LanguageOption) -> Void) {
        self.options = options
        self.selection = selection
        self.onSelect = onSelect
    }

    public var body: some View {
        VStack(spacing: BSpacing.sm) {
            ForEach(options) { option in
                SelectableRow(
                    title: option.nativeName,
                    subtitle: option.englishName == option.nativeName ? nil : option.englishName,
                    isSelected: option.id == selection
                ) { onSelect(option) }
            }
        }
    }
}
