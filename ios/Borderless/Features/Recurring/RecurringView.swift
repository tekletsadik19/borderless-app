import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Standing transfers (#26): what will run next, and the controls to skip,
/// pause, change or stop each one.
struct RecurringView: View {
    @State var model: RecurringViewModel
    let recipients: [Recipient]
    var prefill: Transfer?
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @State private var creating = false
    @State private var editing: RecurringSchedule?
    @State private var cancelling: RecurringSchedule?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                HStack {
                    ScreenHeading("Recurring")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                }
                Text("Send the same amount on a schedule. The rate is set each time it runs, and we remind you the day before.")
                    .bFont(.body).foregroundStyle(BColor.textSecondary)
                if model.failed {
                    Text("We couldn't load your schedules. Pull down to try again.").bFont(.callout).foregroundStyle(BColor.danger)
                }
                if model.schedules.isEmpty && !model.isLoading {
                    emptyState
                } else {
                    ForEach(model.schedules) { card($0) }
                }
                PrimaryButton("New recurring transfer", icon: .clock) { creating = true }
            }
            .padding(BSpacing.lg)
        }
        .refreshable { await model.load() }
        .background(BColor.background)
        .task {
            await model.load()
            if prefill != nil { creating = true }
        }
        .sheet(isPresented: $creating) {
            RecurringEditorView(recipients: recipients, prefill: prefill) { recipient, amount, frequency, key in
                await model.create(recipient: recipient, amount: amount, frequency: frequency, key: key)
            }
        }
        .sheet(item: $editing) { schedule in
            RecurringFrequencySheet(current: schedule.frequency) { frequency in
                await model.update(schedule, frequency: frequency)
            }
            .presentationDetents([.medium])
        }
        .confirmationDialog("Stop this schedule?", isPresented: Binding(get: { cancelling != nil }, set: { if !$0 { cancelling = nil } }), titleVisibility: .visible) {
            Button("Stop schedule", role: .destructive) { if let item = cancelling { Task { await model.cancel(item) } } }
            Button("Keep it", role: .cancel) {}
        } message: {
            Text("A transfer that is already on its way is not affected.")
        }
    }

    private var emptyState: some View {
        VStack(spacing: BSpacing.xs) {
            Ph(.clock, .regular, size: 32).foregroundStyle(BColor.accent).accessibilityHidden(true)
            Text("Nothing scheduled yet").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Rent, school fees, or a monthly gift: set it once.").bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity).cardStyle()
    }

    private func card(_ schedule: RecurringSchedule) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack(alignment: .firstTextBaseline) {
                Text(verbatim: schedule.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Spacer()
                Text(verbatim: schedule.amount.formatted(in: locale)).bFont(.headline).monospacedDigit().foregroundStyle(BColor.textPrimary)
            }
            Text(verbatim: RecurringFormat.title(schedule.frequency, locale: locale)).bFont(.callout).foregroundStyle(BColor.textSecondary)
            if schedule.status == .paused {
                Text("Paused. Nothing will be sent until you resume.").bFont(.callout).foregroundStyle(BColor.textPrimary)
            } else {
                Text("Next: \(schedule.nextRun.formatted(.dateTime.weekday(.wide).day().month(.wide).locale(locale))). About \(schedule.estimate.compact(in: locale)) at today's rate.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: BSpacing.xs) {
                if schedule.status == .active { chip("Skip next", .arrowUUpLeft) { Task { await model.skipNext(schedule) } } }
                chip(schedule.status == .paused ? "Resume" : "Pause", schedule.status == .paused ? .paperPlaneTilt : .clock) {
                    Task { await model.setPaused(schedule, schedule.status == .active) }
                }
                chip("Edit", .gear) { editing = schedule }
                chip("Stop", .x) { cancelling = schedule }
            }
        }
        .cardStyle()
        .accessibilityElement(children: .contain)
    }

    private func chip(_ title: LocalizedStringKey, _ icon: PhIcon, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title).bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.textPrimary)
                .padding(.horizontal, BSpacing.xs).frame(minHeight: 44)
                .background(BColor.background, in: Capsule())
        }
        .buttonStyle(.plain)
    }
}

extension RecurringSchedule: Hashable {
    public func hash(into hasher: inout Hasher) { hasher.combine(id) }
}

struct RecurringFrequencySheet: View {
    let current: RecurringFrequency
    let onSave: (RecurringFrequency) async -> Void
    @State private var monthly: Bool
    @State private var weekday: Int
    @State private var day: Int
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    init(current: RecurringFrequency, onSave: @escaping (RecurringFrequency) async -> Void) {
        self.current = current
        self.onSave = onSave
        switch current {
        case .weekly(let weekday): _monthly = State(initialValue: false); _weekday = State(initialValue: weekday); _day = State(initialValue: 1)
        case .monthly(let day): _monthly = State(initialValue: true); _weekday = State(initialValue: 2); _day = State(initialValue: day)
        }
    }

    var frequency: RecurringFrequency { monthly ? .monthly(day: day) : .weekly(weekday: weekday) }

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("How often").bFont(.title).foregroundStyle(BColor.textPrimary)
            Picker("How often", selection: $monthly) {
                Text("Monthly").tag(true)
                Text("Weekly").tag(false)
            }
            .pickerStyle(.segmented)
            if monthly {
                Stepper(value: $day, in: 1...28) {
                    Text("On day \(day.formatted(.number.locale(locale)))").bFont(.body).foregroundStyle(BColor.textPrimary)
                }
                Text("Days after the 28th are left out so every month has your day.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            } else {
                Picker("Day", selection: $weekday) {
                    ForEach(1...7, id: \.self) { Text(Calendar.current.weekdaySymbols[$0 - 1]).tag($0) }
                }
                .pickerStyle(.wheel).frame(height: 120)
            }
            Spacer(minLength: 0)
            PrimaryButton("Save") { Task { await onSave(frequency); dismiss() } }
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}

/// Create a schedule: who, how much, how often. Shows an estimate, never a promise.
struct RecurringEditorView: View {
    let recipients: [Recipient]
    var prefill: Transfer?
    let onCreate: (Recipient, Money, RecurringFrequency, String) async -> Bool
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var recipientID: String?
    @State private var amountText = ""
    @State private var frequency: RecurringFrequency = .monthly(day: 1)
    @State private var picking = false
    @State private var saving = false
    @State private var failed = false
    @State private var key = UUID().uuidString

    private var recipient: Recipient? { recipients.first { $0.id == recipientID } }
    private var whole: Int64? { Int64(amountText).flatMap { $0 > 0 ? $0 : nil } }
    private var canSave: Bool { recipient != nil && whole != nil && !saving }

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("New recurring transfer").bFont(.title).foregroundStyle(BColor.textPrimary)
            Menu {
                ForEach(recipients) { person in Button(person.displayName) { recipientID = person.id } }
            } label: {
                field("To", recipient?.displayName ?? String(localized: "Choose a person", locale: locale))
            }
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text("Amount in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
                TextField("100", text: $amountText).keyboardType(.numberPad).bFont(.title).monospacedDigit()
                    .onChange(of: amountText) { _, new in amountText = String(new.filter(\.isNumber).prefix(5)) }
                    .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            Button { picking = true } label: { field("Repeats", RecurringFormat.title(frequency, locale: locale)) }.buttonStyle(.plain)
            if let whole {
                Text("About \(Money.etb(Int64((Double(whole * 100) * Currency.eur.etbRate).rounded())).compact(in: locale)) at today's rate. The real rate is set each time it runs.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            if failed { Text("We couldn't save it. Try again.").bFont(.callout).foregroundStyle(BColor.danger) }
            Spacer(minLength: 0)
            PrimaryButton("Start schedule") {
                guard let recipient, let whole else { return }
                saving = true
                Task {
                    let ok = await onCreate(recipient, .eur(whole * 100), frequency, key)
                    saving = false
                    if ok { dismiss() } else { failed = true }
                }
            }
            .disabled(!canSave)
        }
        .padding(BSpacing.lg).background(BColor.background)
        .sheet(isPresented: $picking) { RecurringFrequencySheet(current: frequency) { frequency = $0 }.presentationDetents([.medium]) }
        .onAppear {
            guard let prefill else { return }
            recipientID = recipients.first { $0.displayName == prefill.recipientName }?.id
            amountText = String(prefill.send.minorUnits / 100)
        }
    }

    private func field(_ title: LocalizedStringKey, _ value: String) -> some View {
        HStack {
            Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
            Spacer()
            Text(verbatim: value).bFont(.body).foregroundStyle(BColor.textPrimary)
            Ph(.caretDown, .bold, size: 12).foregroundStyle(BColor.textSecondary)
        }
        .padding(BSpacing.sm).frame(minHeight: BSize.row)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }
}
