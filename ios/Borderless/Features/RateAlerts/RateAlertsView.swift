import BorderlessNetworking
import BorderlessUI
import Charts
import SwiftUI

/// Rate alerts: set a target, get told when it hits. The view is a sheet
/// opened from the "Rate alerts" tile on Home.
struct RateAlertsView: View {
    @State var model: RateAlertsViewModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    init(model: RateAlertsViewModel? = nil) {
        _model = State(initialValue: model ?? RateAlertsViewModel())
    }

    var body: some View {
        NavigationStack {
            content
                .background(BColor.background)
                .navigationTitle(Text("Rate alerts"))
                .navigationBarTitleDisplayMode(.large)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button { dismiss() } label: {
                            Ph(.x, .bold, size: 16)
                                .foregroundStyle(BColor.textPrimary)
                                .frame(width: BSize.button, height: BSize.button)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(Text("Close"))
                    }
                }
                .task { await model.load() }
                .sheet(isPresented: Binding(get: { model.state.isCreating }, set: { if !$0 { model.send(.cancelEdit) } })) {
                    EditAlertSheet(model: model)
                }
        }
    }

    @ViewBuilder private var content: some View {
        switch model.state.phase {
        case .loading:
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        case .failed:
            VStack(spacing: BSpacing.sm) {
                Text("Couldn't load rate alerts.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                Button("Try again") { Task { await model.load() } }.bFont(.headline).foregroundStyle(BColor.accent)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        case .loaded:
            loaded
        }
    }

    private var loaded: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                currentRateCard
                if let history = model.state.history { sparkline(history) }
                alertsList
                PrimaryButton("Set a new alert", icon: .bellRinging) { model.send(.startCreate) }
            }
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .scrollIndicators(.hidden)
    }

    // MARK: - Current Rate

    private var currentRateCard: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Current rate").bFont(.callout).foregroundStyle(BColor.textSecondary)
            HStack(alignment: .firstTextBaseline, spacing: BSpacing.xs) {
                Text("1 EUR = ").bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(model.state.currentRate, format: .number.precision(.fractionLength(1)))
                    .bFont(.largeTitle).monospacedDigit()
                    .foregroundStyle(BColor.accent)
                    .contentTransition(.numericText())
                Text("ETB").bFont(.headline).foregroundStyle(BColor.textPrimary)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .cardStyle()
    }

    // MARK: - Sparkline

    private func sparkline(_ history: RateHistory) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("30-day trend").bFont(.callout).foregroundStyle(BColor.textSecondary)
            Chart(history.points, id: \.date) { point in
                LineMark(x: .value("Date", point.date), y: .value("Rate", point.rate))
                    .foregroundStyle(BColor.accent)
                AreaMark(x: .value("Date", point.date), y: .value("Rate", point.rate))
                    .foregroundStyle(
                        .linearGradient(
                            colors: [BColor.accent.opacity(0.3), BColor.accent.opacity(0.0)],
                            startPoint: .top, endPoint: .bottom
                        )
                    )
            }
            .chartYScale(domain: history.low...history.high)
            .chartXAxis(.hidden)
            .chartYAxis {
                AxisMarks(position: .trailing) { value in
                    AxisValueLabel {
                        if let rate = value.as(Double.self) {
                            Text(rate, format: .number.precision(.fractionLength(0)))
                                .bFont(.caption).foregroundStyle(BColor.textSecondary)
                        }
                    }
                }
            }
            .frame(height: 120)
            HStack {
                Text("Low: \(history.low, format: .number.precision(.fractionLength(1)))").bFont(.caption).foregroundStyle(BColor.textSecondary)
                Spacer()
                Text("High: \(history.high, format: .number.precision(.fractionLength(1)))").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
        }
        .cardStyle()
    }

    // MARK: - Alerts List

    private var alertsList: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Your alerts").bFont(.headline).foregroundStyle(BColor.textPrimary)
            if model.state.alerts.isEmpty {
                VStack(spacing: BSpacing.sm) {
                    Ph(.bellRinging, .regular, size: 36).foregroundStyle(BColor.textSecondary)
                    Text("No alerts yet").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("Set a target rate and we'll let you know when it's time to send.")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity).padding(.vertical, BSpacing.lg)
            } else {
                VStack(spacing: 0) {
                    ForEach(model.state.alerts) { alert in
                        AlertRow(alert: alert, onEdit: { model.send(.startEdit(alert)) }, onDelete: { Task { await model.delete(alert) } })
                        if alert.id != model.state.alerts.last?.id {
                            Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 60)
                        }
                    }
                }
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
        }
    }
}

// MARK: - Alert Row

private struct AlertRow: View {
    let alert: RateAlert
    let onEdit: () -> Void
    let onDelete: () -> Void

    var body: some View {
        HStack(spacing: BSpacing.sm) {
            Ph(alert.isActive ? .bellRinging : .bellSlash, alert.isActive ? .fill : .regular, size: 20)
                .foregroundStyle(alert.isTriggered ? BColor.success : alert.isActive ? BColor.accent : BColor.textSecondary)
                .frame(width: 36, height: 36)
                .background(BColor.background, in: Circle())
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: alert.pairLabel).bFont(.headline).foregroundStyle(BColor.textPrimary)
                HStack(spacing: BSpacing.xs) {
                    Text("Target: \(alert.targetRate, format: .number.precision(.fractionLength(1)))").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    if alert.isTriggered {
                        Text("Reached!").bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.success)
                            .padding(.horizontal, BSpacing.xs).padding(.vertical, 2)
                            .background(BColor.success.opacity(0.15), in: Capsule())
                    }
                }
            }
            Spacer(minLength: BSpacing.xs)
            Menu {
                Button { onEdit() } label: { Label("Edit", systemImage: "pencil") }
                Button(role: .destructive) { onDelete() } label: { Label("Delete", systemImage: "trash") }
            } label: {
                Ph(.dotsThreeVertical, .bold, size: 18).foregroundStyle(BColor.textSecondary)
                    .frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .accessibilityLabel(Text("Alert options"))
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(minHeight: BSize.row)
        .accessibilityElement(children: .combine)
    }
}

// MARK: - Edit / Create Sheet

private struct EditAlertSheet: View {
    let model: RateAlertsViewModel
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool

    private var isEditing: Bool { model.state.editingAlert != nil }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        Text("Current rate").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        Text("1 EUR = \(model.state.currentRate, format: .number.precision(.fractionLength(1))) ETB")
                            .bFont(.title).foregroundStyle(BColor.textPrimary)
                    }
                    VStack(alignment: .leading, spacing: BSpacing.sm) {
                        Text("Alert me when the rate reaches").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
                            .accessibilityAddTraits(.isHeader)
                        HStack {
                            Text("1 EUR =").bFont(.headline).foregroundStyle(BColor.textPrimary)
                            TextField("e.g. 170", text: Binding(
                                get: { model.state.targetRateText },
                                set: { model.send(.setTargetRate($0)) }
                            ))
                            .bFont(.title).monospacedDigit()
                            .keyboardType(.decimalPad)
                            .foregroundStyle(BColor.textPrimary)
                            .focused($focused)
                            Text("ETB").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        }
                        .padding(BSpacing.md)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    }
                    if model.state.saveFailed {
                        Text("Something went wrong. Check your connection and try again.")
                            .bFont(.callout).foregroundStyle(BColor.danger)
                    }
                    Text("We'll send a notification when the rate hits your target. Alerts respect your notification settings.")
                        .bFont(.caption).foregroundStyle(BColor.textSecondary)
                    PrimaryButton(isEditing ? "Update alert" : "Set alert", icon: .bellRinging) {
                        Task { await model.save() }
                    }
                    .disabled(!model.state.canSave)
                }
                .padding(BSpacing.lg)
            }
            .background(BColor.background)
            .navigationTitle(Text(isEditing ? "Edit alert" : "New rate alert"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { model.send(.cancelEdit) }
                }
            }
            .onAppear { focused = true }
        }
    }
}
