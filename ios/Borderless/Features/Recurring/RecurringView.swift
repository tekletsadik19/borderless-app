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
        ServicePage(
            title: "Recurring",
            subtitle: "Send the same amount on a schedule. The rate is set each time it runs, and we remind you the day before.",
            onBack: { dismiss() }
        ) {
            if model.failed {
                Label { Text("We couldn't load your schedules. Pull down to try again.") } icon: { Ph(.warningCircle, .bold, size: 16) }
                    .bFont(.callout).foregroundStyle(BColor.danger)
            }
            if model.schedules.isEmpty && !model.isLoading {
                ServiceEmpty(icon: .clock, title: "Nothing scheduled yet", message: "Rent, school fees, or a monthly gift: set it once.")
            } else {
                ForEach(model.schedules) { card($0) }
            }
        } footer: {
            PrimaryButton("New recurring transfer", icon: .clock) { creating = true }
        }
        .task {
            await model.load()
            if prefill != nil { creating = true }
        }
        .fullScreenCover(isPresented: $creating) {
            RecurringEditorView(recipients: recipients, prefill: prefill) { recipient, amount, frequency, key in
                await model.create(recipient: recipient, amount: amount, frequency: frequency, key: key)
            }
        }
        .fullScreenCover(item: $editing) { schedule in
            RecurringFrequencyPage(current: schedule.frequency) { frequency in
                await model.update(schedule, frequency: frequency)
            }
        }
        .confirmationDialog("Stop this schedule?", isPresented: Binding(get: { cancelling != nil }, set: { if !$0 { cancelling = nil } }), titleVisibility: .visible) {
            Button("Stop schedule", role: .destructive) { if let item = cancelling { Task { await model.cancel(item) } } }
            Button("Keep it", role: .cancel) {}
        } message: {
            Text("A transfer that is already on its way is not affected.")
        }
    }

    private func card(_ schedule: RecurringSchedule) -> some View {
        let paused = schedule.status == .paused
        return VStack(alignment: .leading, spacing: BSpacing.md) {
            HStack(spacing: BSpacing.sm) {
                ServiceTile(text: ActivityFormat.initials(schedule.recipientName))
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: schedule.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    Text(verbatim: RecurringFormat.title(schedule.frequency, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: BSpacing.xs)
                VStack(alignment: .trailing, spacing: 4) {
                    Text(verbatim: schedule.amount.formatted(in: locale)).bFont(.headline).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    Text(paused ? "Paused" : "Active").bFont(.caption, weight: .semibold)
                        .foregroundStyle(paused ? BColor.textSecondary : BColor.success)
                        .padding(.horizontal, BSpacing.xs).frame(minHeight: 22)
                        .background((paused ? BColor.textSecondary : BColor.success).opacity(0.12), in: Capsule())
                }
            }
            HStack(alignment: .top, spacing: BSpacing.xs) {
                Ph(paused ? .clock : .paperPlaneTilt, .fill, size: 14).foregroundStyle(BColor.textSecondary).padding(.top, 2)
                if paused {
                    Text("Paused. Nothing will be sent until you resume.").bFont(.callout).foregroundStyle(BColor.textPrimary)
                } else {
                    Text("Next: \(schedule.nextRun.formatted(.dateTime.weekday(.wide).day().month(.wide).locale(locale))). About \(schedule.estimate.compact(in: locale)) at today's rate.")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            Rectangle().fill(BColor.separator).frame(height: 1)
            HStack(spacing: 0) {
                if schedule.status == .active { action("Skip next", .caretRight) { Task { await model.skipNext(schedule) } } }
                action(paused ? "Resume" : "Pause", paused ? .paperPlaneTilt : .clock) { Task { await model.setPaused(schedule, schedule.status == .active) } }
                action("Edit", .gear) { editing = schedule }
                action("Stop", .x, tint: BColor.danger) { cancelling = schedule }
            }
        }
        .padding(BSpacing.md)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.lg))
        .accessibilityElement(children: .contain)
    }

    private func action(_ title: LocalizedStringKey, _ icon: PhIcon, tint: Color = BColor.textPrimary, run: @escaping () -> Void) -> some View {
        Button(action: run) {
            VStack(spacing: 4) {
                Ph(icon, .bold, size: 16).foregroundStyle(tint)
                Text(title).bFont(.caption, weight: .semibold).foregroundStyle(tint).lineLimit(1).minimumScaleFactor(0.8)
            }
            .frame(maxWidth: .infinity, minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

extension RecurringSchedule: Hashable {
    public func hash(into hasher: inout Hasher) { hasher.combine(id) }
}

/// How often: monthly on a day, or weekly on a weekday.
struct RecurringFrequencyPage: View {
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
        ServicePage(title: "How often", subtitle: LocalizedStringKey(RecurringFormat.title(frequency, locale: locale)), onBack: { dismiss() }) {
            HStack(spacing: BSpacing.xs) {
                ServiceChip(title: "Monthly", selected: monthly) { monthly = true }
                ServiceChip(title: "Weekly", selected: !monthly) { monthly = false }
            }
            if monthly {
                VStack(alignment: .leading, spacing: BSpacing.sm) {
                    Stepper(value: $day, in: 1...28) {
                        Text("On day \(day.formatted(.number.locale(locale)))").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    }
                    Text("Days after the 28th are left out so every month has your day.").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                .padding(BSpacing.md).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            } else {
                let names = Calendar.current.weekdaySymbols
                ServiceGroup {
                    ForEach(Array(1...7), id: \.self) { index in
                        Button { weekday = index } label: {
                            HStack {
                                Text(verbatim: names[index - 1]).bFont(.headline).foregroundStyle(BColor.textPrimary)
                                Spacer()
                                SelectionMark(selected: weekday == index)
                            }
                            .padding(.horizontal, BSpacing.md).frame(minHeight: 52).contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(weekday == index ? .isSelected : [])
                        if index < 7 { ServiceDivider(inset: BSpacing.md) }
                    }
                }
            }
        } footer: {
            PrimaryButton("Save") { Task { await onSave(frequency); dismiss() } }
        }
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
        ServicePage(title: "New recurring transfer", subtitle: "Set it once. Change or stop it anytime.", onBack: { dismiss() }) {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                Text("To").bFont(.callout).foregroundStyle(BColor.textSecondary)
                ScrollView(.horizontal) {
                    HStack(spacing: BSpacing.md) {
                        ForEach(recipients) { person in
                            let selected = recipientID == person.id
                            Button { recipientID = person.id } label: {
                                VStack(spacing: BSpacing.xs) {
                                    ServiceTile(text: ActivityFormat.initials(person.displayName), size: 56)
                                        .overlay(Circle().strokeBorder(selected ? BColor.accent : .clear, lineWidth: 2.5).padding(-4))
                                    Text(verbatim: person.displayName).bFont(.caption, weight: selected ? .semibold : .regular)
                                        .foregroundStyle(BColor.textPrimary).lineLimit(1).frame(width: 68)
                                }
                                .padding(4)
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(selected ? .isSelected : [])
                        }
                    }
                    .padding(.leading, -4)
                }
                .scrollIndicators(.hidden)
            }
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                ServiceAmountField(prefix: "€", prompt: "0", text: $amountText)
                Text("Amount in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Button { picking = true } label: {
                HStack {
                    Text("Repeats").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    Spacer()
                    Text(verbatim: RecurringFormat.title(frequency, locale: locale)).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
                }
                .padding(.horizontal, BSpacing.md).frame(minHeight: BSize.row)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            .buttonStyle(.plain)
            if let whole {
                Label { Text("About \(Money.etb(Int64((Double(whole * 100) * Currency.eur.etbRate).rounded())).compact(in: locale)) at today's rate. The real rate is set each time it runs.") }
                    icon: { Ph(.globe, .bold, size: 14) }
                    .bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            if failed { Text("We couldn't save it. Try again.").bFont(.callout).foregroundStyle(BColor.danger) }
        } footer: {
            PrimaryButton("Start schedule", isLoading: saving) {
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
        .fullScreenCover(isPresented: $picking) { RecurringFrequencyPage(current: frequency) { frequency = $0 } }
        .onAppear {
            guard let prefill else { return }
            recipientID = recipients.first { $0.displayName == prefill.recipientName }?.id
            amountText = String(prefill.send.minorUnits / 100)
        }
    }
}
