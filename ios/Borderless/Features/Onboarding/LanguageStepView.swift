import BorderlessNetworking
import BorderlessUI
import SwiftUI

extension AppLanguage {
    /// Shown in the language's own script whatever the UI language is.
    var option: LanguageOption {
        switch self {
        case .english: LanguageOption(id: "en", nativeName: "English", englishName: "English")
        case .amharic: LanguageOption(id: "am", nativeName: "አማርኛ", englishName: "Amharic")
        case .afaanOromo: LanguageOption(id: "om", nativeName: "Afaan Oromoo", englishName: "Oromo")
        case .tigrinya: LanguageOption(id: "ti", nativeName: "ትግርኛ", englishName: "Tigrinya")
        }
    }
}

struct LanguageStepView: View {
    let model: OnboardingViewModel

    var body: some View {
        let state = model.state
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            StepHeading(title: "Choose your language", subtitle: "You can change this later in Settings.")
            LanguagePickerView(
                options: AppLanguage.allCases.map(\.option),
                selection: state.language?.option.id
            ) { option in
                if let language = AppLanguage.allCases.first(where: { $0.option.id == option.id }) {
                    model.send(.selectLanguage(language))
                }
            }
            Spacer()
            PrimaryButton("Continue") { model.send(.continueFromLanguage) }
                .disabled(!state.canContinueFromLanguage)
        }
    }
}
