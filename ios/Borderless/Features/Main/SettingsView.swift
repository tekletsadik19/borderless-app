import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct SettingsView: View {
    let model: AppModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                Text("Settings").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                Text("Language").bFont(.headline).foregroundStyle(BColor.textSecondary)
                LanguagePickerView(
                    options: AppLanguage.allCases.map(\.option),
                    selection: model.language.option.id
                ) { option in
                    if let language = AppLanguage.allCases.first(where: { $0.option.id == option.id }) {
                        model.changeLanguage(language)
                    }
                }
                Button { model.signOut() } label: {
                    Text("Sign out")
                        .bFont(.headline)
                        .foregroundStyle(BColor.danger)
                        .frame(maxWidth: .infinity, minHeight: BSize.button)
                        .background(BColor.surface, in: Capsule())
                }
                .padding(.top, BSpacing.md)
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
    }
}
