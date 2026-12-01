import BorderlessNetworking
import BorderlessUI
import Charts
import SwiftUI

/// Rate alerts: set a target, get told when it hits. A full page opened from
/// the "Rate alerts" tile on Home.
struct RateAlertsView: View {
    @State var model: RateAlertsViewModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    init(model: RateAlertsViewModel? = nil) {
        _model = State(initialValue: model ?? RateAlertsViewModel())
    }

    var body: some View {
        ServicePage(title: "Rate alerts", subtitle: "Set a target and we'll tell you when the rate gets there.", onBack: { dismiss() }) {
            switch model.state.phase {
            case .loading:
                ProgressView().frame(maxWidth: .infinity, minHeight: 240)
            case .failed:
                VStack(spacing: BSpacing.sm) {
                    ServiceEmpty(icon: .warningCircle, title: "Couldn't load rate alerts", message: "Check your connection and try again.")
                    Button { Task { await model.load() } } label: {
                        Text("Try again").bFont(.headline).foregroundStyle(BColor.accent).frame(minHeight: 44)
                    }
                    .buttonStyle(.plain)
                }
            case .loaded:
                rateCard
                alertsList
            }
        } footer: {
            if model.state.phase == .loaded {
                PrimaryButton("Set a new alert", icon: .bellRinging) { model.send(.startCreate) }
            }
        }
        .task { await model.load() }
        .fullScreenCover(isPresented: Binding(get: { model.state.isCreating }, set: { if !$0 { model.send(.cancelEdit) } })) {
            EditAlertPage(model: model)
        }
    }

    // MARK: Current rate

    private var rateCard: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                Text("Current rate").bFont(.callout).foregroundStyle(BColor.textSecondary)
                HStack(alignment: .firstTextBaseline, spacing: BSpacing.xs) {
                    Text("1 EUR =").bFont(.headline).foregroundStyle(BColor.textSecondary)
                    Text(model.state.currentRate, format: .number.precision(.fractionLength(1)))
                        .bFont(.display).monospacedDigit().foregroundStyle(BColor.textPrimary)
                        .contentTransition(.numericText())
                    Text("ETB").bFont(.headline).foregroundStyle(BColor.textSecondary)
                }
                .accessibilityElement(children: .combine)
            }
            if let history = model.state.history { sparkline(history) }
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.lg))
    }

    private func sparkline(_ history: RateHistory) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Chart(history.points, id: \.date) { point in
                LineMark(x: .value("Date", point.date), y: .value("Rate", point.rate))
                    .foregroundStyle(BColor.accent).lineStyle(StrokeStyle(lineWidth: 2.5, lineCap: .round, lineJoin: .round))
                AreaMark(x: .value("Date", point.date), yStart: .value("Base", history.low), yEnd: .value("Rate", point.rate))
                    .foregroundStyle(.linearGradient(colors: [BColor.accent.opacity(0.22), BColor.accent.opacity(0)], startPoint: .top, endPoint: .bottom))
            }
            .chartYScale(domain: history.low...history.high)
            .chartXAxis(.hidden)
            .chartYAxis(.hidden)
            .frame(height: 110)
            .clipped()
            HStack {
                Text("30 days").bFont(.caption, weight: .semibold).foregroundStyle(BColor.textSecondary)
                Spacer()
                Text("Low \(history.low, format: .number.precision(.fractionLength(1)))").bFont(.caption).foregroundStyle(BColor.textSecondary)
                Text("·").foregroundStyle(BColor.textSecondary)
                Text("High \(history.high, format: .number.precision(.fractionLength(1)))").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
        }
    }

    // MARK: Alerts

    private var alertsList: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Your alerts").bFont(.headline).foregroundStyle(BColor.textPrimary)
            if model.state.alerts.isEmpty {
                ServiceEmpty(icon: .bellRinging, title: "No alerts yet", message: "Set a target rate and we'll let you know when it's time to send.")
            } else {
                ServiceGroup {
                    ForEach(model.state.alerts) { alert in
                        AlertRow(alert: alert, onEdit: { model.send(.startEdit(alert)) }, onDelete: { Task { await model.delete(alert) } })
                        if alert.id != model.state.alerts.last?.id { ServiceDivider(inset: 64) }
                    }
                }
            }
        }
    }
}

// MARK: - Alert row

private struct AlertRow: View {
    let alert: RateAlert
    let onEdit: () -> Void
    let onDelete: () -> Void

    var body: some View {
        let tint: Color = alert.isTriggered ? BColor.success : alert.isActive ? BColor.accent : BColor.textSecondary
        HStack(spacing: BSpacing.sm) {
            Ph(alert.isActive ? .bellRinging : .bellSlash, alert.isActive ? .fill : .regular, size: 18)
                .foregroundStyle(tint)
                .frame(width: 40, height: 40)
                .background(tint.opacity(0.12), in: Circle())
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: alert.pairLabel).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text("Target \(alert.targetRate, format: .number.precision(.fractionLength(1)))").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: BSpacing.xs)
            if alert.isTriggered {
                Text("Reached!").bFont(.caption, weight: .semibold).foregroundStyle(BColor.success)
                    .padding(.horizontal, BSpacing.xs).frame(minHeight: 24)
                    .background(BColor.success.opacity(0.14), in: Capsule())
            }
            Menu {
                Button { onEdit() } label: { Label("Edit", systemImage: "pencil") }
                Button(role: .destructive) { onDelete() } label: { Label("Delete", systemImage: "trash") }
            } label: {
                Ph(.dotsThree, .bold, size: 18).foregroundStyle(BColor.textSecondary)
                    .frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .accessibilityLabel(Text("Alert options"))
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(minHeight: 68)
        .accessibilityElement(children: .combine)
    }
}

// MARK: - Create / edit

private struct EditAlertPage: View {
    let model: RateAlertsViewModel
    @FocusState private var focused: Bool
    @Environment(\.locale) private var locale

    private var isEditing: Bool { model.state.editingAlert != nil }
    private var target: Double? { Double(model.state.targetRateText.replacingOccurrences(of: ",", with: ".")) }

    var body: some View {
        ServicePage(title: isEditing ? "Edit alert" : "New rate alert", subtitle: "Alert me when the rate reaches", onBack: { model.send(.cancelEdit) }) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text("1 EUR =").bFont(.title, weight: .regular).foregroundStyle(BColor.textSecondary)
                    TextField("170", text: Binding(get: { model.state.targetRateText }, set: { model.send(.setTargetRate($0)) }))
                        .keyboardType(.decimalPad).focused($focused)
                        .bFont(.display).monospacedDigit().minimumScaleFactor(0.5).lineLimit(1)
                    Text("ETB").bFont(.title, weight: .regular).foregroundStyle(BColor.textSecondary)
                }
                if let target, model.state.currentRate > 0 {
                    let delta = target - model.state.currentRate
                    Text(delta >= 0
                         ? "\(delta, format: .number.precision(.fractionLength(1))) above today's rate"
                         : "\(-delta, format: .number.precision(.fractionLength(1))) below today's rate")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary)
                } else {
                    Text("Today's rate is \(model.state.currentRate, format: .number.precision(.fractionLength(1)))").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
            }
            HStack(spacing: BSpacing.xs) {
                ForEach([1.0, 2.0, 5.0], id: \.self) { step in
                    Button { model.send(.setTargetRate(String(format: "%.1f", model.state.currentRate + step))) } label: {
                        Text("+\(step, format: .number.precision(.fractionLength(0)))").bFont(.callout, weight: .semibold).monospacedDigit()
                            .foregroundStyle(BColor.textPrimary).frame(maxWidth: .infinity, minHeight: 40)
                            .background(BColor.surface, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Today's rate plus \(step, format: .number.precision(.fractionLength(0)))"))
                }
            }
            if model.state.saveFailed {
                Text("Something went wrong. Check your connection and try again.").bFont(.callout).foregroundStyle(BColor.danger)
            }
            Label { Text("We'll send a notification when the rate hits your target. Alerts respect your notification settings.") }
                icon: { Ph(.bellRinging, .regular, size: 14) }
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
        } footer: {
            PrimaryButton(isEditing ? "Update alert" : "Set alert", icon: .bellRinging) { Task { await model.save() } }
                .disabled(!model.state.canSave)
        }
        .onAppear { focused = true }
    }
}
