import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Starting to hold a currency the wallet doesn't have yet (#43). Converting
/// into a new currency already added it to the wallet; this is the direct
/// path — pick a currency, then top it up, without detouring through a
/// balance you don't want to touch.
struct AddCurrencySheet: View {
    let held: Set<Currency>
    let onSelect: (Currency) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    private var available: [Currency] { Currency.allCases.filter { !held.contains($0) } }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 0) {
                    ForEach(available) { currency in
                        Button {
                            dismiss()
                            onSelect(currency)
                        } label: {
                            HStack(spacing: BSpacing.sm) {
                                FlagIcon(regionCode: currency.regionCode, size: 28)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(verbatim: currency.code).bFont(.headline).foregroundStyle(BColor.textPrimary)
                                    Text(verbatim: name(for: currency)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                                }
                                Spacer()
                                Ph(.caretRight, .bold, size: 14).foregroundStyle(BColor.textSecondary)
                            }
                            .padding(.horizontal, BSpacing.md)
                            .frame(minHeight: BSize.row)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        if currency != available.last { Divider().overlay(BColor.separator).padding(.leading, BSpacing.md + 28 + BSpacing.sm) }
                    }
                }
            }
            .background(BColor.background)
            .navigationTitle(Text("Add a currency"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
        }
    }

    private func name(for currency: Currency) -> String {
        locale.localizedString(forCurrencyCode: currency.code) ?? currency.code
    }
}
