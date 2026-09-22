import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// One conversation (#36/#37): text and live transfer cards, oldest first.
struct ChatPayThreadView: View {
    @State var model: ChatPayThreadViewModel
    /// Shown until the real thread loads (and always, for a 1:1 thread).
    let fallbackTitle: String
    let onOpenTransfer: (Transfer) -> Void
    /// Opens Send prefilled to this person: the chat is Chat *Pay*, so money is never more than a tap away.
    var onSend: (() -> Void)?
    /// Approving a request opens Send prefilled with its amount and purpose (#38);
    /// the sender still confirms in Review, so approving alone never sends anything.
    var onApproveRequest: ((ChatPayMoneyRequest) -> Void)?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @FocusState private var focused: Bool
    @State private var declining: ChatPayMoneyRequest?
    @State private var requesting = false
    @State private var payingPhoto: ChatPayBillPhoto?
    @State private var recorder = VoiceRecorder()

    private var title: String { model.thread?.displayName ?? fallbackTitle }
    private var isGroup: Bool { model.thread?.isGroup ?? false }

    var body: some View {
        VStack(spacing: 0) {
            header
            messages
            if recorder.isRecording { recordingBar } else { composer }
        }
        .background(BColor.background)
        .task { await model.load() }
        .onDisappear { model.stopWatching() }
        .sheet(item: $declining) { request in
            DeclineRequestSheet(request: request, locale: locale) { reason in
                await model.respond(to: request, approve: false, reason: reason)
            }
            .presentationDetents([.medium])
        }
        .sheet(isPresented: $requesting) {
            RequestMoneySheet { amount, purpose in
                await model.requestMoney(amount: amount, purpose: purpose)
            }
            .presentationDetents([.medium])
        }
        .sheet(item: $payingPhoto) { photo in
            PayBillPhotoSheet(photo: photo, client: model.bills) { biller, reference, name, quote in
                await model.payBillPhoto(photo, biller: biller, reference: reference, confirmedName: name, quote: quote)
            }
        }
        .alert("Microphone access is off", isPresented: Binding(get: { recorder.permissionDenied }, set: { _ in })) {
            Button("OK") {}
        } message: {
            Text("Turn it on in Settings to record a voice note.")
        }
    }

    /// An actual app bar: its own background and a hairline edge, so the
    /// screen reads as a place with a top and a bottom, not content floating
    /// on the same flat background as everything behind it.
    private var header: some View {
        VStack(spacing: 0) {
            HStack(spacing: BSpacing.sm) {
                Button { dismiss() } label: {
                    Ph(.caretLeft, .bold, size: 20).foregroundStyle(BColor.accent)
                        .frame(width: 44, height: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                if isGroup {
                    Ph(.users, .fill, size: 18).foregroundStyle(BColor.accent)
                        .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                        .accessibilityHidden(true)
                } else {
                    Text(ActivityFormat.initials(title)).bFont(.callout, weight: .semibold).foregroundStyle(BColor.accent)
                        .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                        .accessibilityHidden(true)
                }
                VStack(alignment: .leading, spacing: 0) {
                    Text(verbatim: title).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    if isGroup {
                        Text("\((model.thread?.participantIDs.count ?? 0)) people").bFont(.caption).foregroundStyle(BColor.textSecondary)
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(.leading, BSpacing.xs).padding(.trailing, BSpacing.lg)
            .frame(height: BSize.topBar)
            Rectangle().fill(BColor.separator).frame(height: 0.5)
        }
        .background(BColor.surface)
    }

    private var messages: some View {
        ScrollViewReader { proxy in
            ScrollView {
                let all = model.thread?.messages ?? []
                if all.isEmpty && !model.recipientIsTyping {
                    emptyState
                } else {
                    LazyVStack(spacing: BSpacing.xs) {
                        ForEach(Array(all.enumerated()), id: \.element.id) { index, message in
                            if index == 0 || !Calendar.current.isDate(message.sentAt, inSameDayAs: all[index - 1].sentAt) {
                                dayDivider(message.sentAt)
                            }
                            bubble(message).id(message.id)
                        }
                        // Dots, not a sentence: the widely recognised typing pattern.
                        if model.recipientIsTyping {
                            typingIndicator.id("typing")
                        }
                    }
                    .padding(.horizontal, BSpacing.lg)
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: model.thread?.messages.count) { scrollToEnd(proxy) }
            .onChange(of: model.recipientIsTyping) { scrollToEnd(proxy) }
            .onAppear { scrollToEnd(proxy) }
        }
    }

    /// A blank thread reads as broken, not new — say who it's with and give
    /// the one thing there is to do here.
    private var emptyState: some View {
        VStack(spacing: BSpacing.sm) {
            Text(ActivityFormat.initials(title)).bFont(.title).foregroundStyle(BColor.accent)
                .frame(width: 72, height: 72).background(BColor.surface, in: Circle())
                .accessibilityHidden(true)
            Text("Say hello to \(title)").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Messages and transfers with \(title) show up here.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
        }
        .padding(.horizontal, BSpacing.xl)
        .frame(maxWidth: .infinity, minHeight: 320)
    }

    private func dayDivider(_ date: Date) -> some View {
        Text(ActivityFormat.day(date, locale: locale))
            .bFont(.caption, weight: .semibold).foregroundStyle(BColor.textSecondary)
            .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xxs)
            .background(BColor.surface, in: Capsule())
            .frame(maxWidth: .infinity)
            .padding(.vertical, BSpacing.xs)
    }

    private func scrollToEnd(_ proxy: ScrollViewProxy) {
        withAnimation { proxy.scrollTo(model.recipientIsTyping ? "typing" : model.thread?.messages.last?.id, anchor: .bottom) }
    }

    private var typingIndicator: some View {
        HStack(spacing: 4) {
            ForEach(0..<3, id: \.self) { _ in
                Circle().fill(BColor.textSecondary).frame(width: 6, height: 6)
            }
        }
        .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityLabel(Text("Typing"))
    }

    @ViewBuilder private func bubble(_ message: ChatPayMessage) -> some View {
        switch message {
        case .text(let text): textBubble(text)
        case .transferCard(let card): transferBubble(card)
        case .moneyRequest(let request): requestBubble(request)
        case .billPhoto(let photo): billPhotoBubble(photo)
        case .voiceNote(let note): voiceNoteBubble(note)
        }
    }

    private func textBubble(_ text: ChatPayText) -> some View {
        HStack(alignment: .bottom, spacing: BSpacing.xs) {
            if !text.isMine { incomingAvatar(text.senderName) }
            VStack(alignment: text.isMine ? .trailing : .leading, spacing: 2) {
                if let sender = text.senderName, !text.isMine {
                    Text(verbatim: sender).bFont(.caption, weight: .semibold).foregroundStyle(BColor.textSecondary)
                }
                Text(verbatim: text.body).bFont(.body)
                    .foregroundStyle(text.isMine ? BColor.onInk : BColor.textPrimary)
                    .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                    .background(text.isMine ? BColor.ink : BColor.surface, in: bubbleShape(mine: text.isMine))
                    // A bubble that fills the width reads like an alert, not a message.
                    .frame(maxWidth: 260, alignment: text.isMine ? .trailing : .leading)
                Text(text.sentAt, style: .time)
                    .bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
        }
        .frame(maxWidth: .infinity, alignment: text.isMine ? .trailing : .leading)
        .accessibilityElement(children: .combine)
    }

    /// A small, consistently-placed identity cue next to their messages, so a
    /// long thread is easier to scan at a glance. In a group this is whoever
    /// sent it, not just "the other person".
    private func incomingAvatar(_ senderName: String?) -> some View {
        Text(ActivityFormat.initials(senderName ?? title)).bFont(.caption, weight: .semibold).foregroundStyle(BColor.accent)
            .frame(width: 24, height: 24).background(BColor.surface, in: Circle())
            .accessibilityHidden(true)
    }

    /// #39: a simulated attachment; tapping it (mine, unpaid) opens the real
    /// #30 bill-pay flow to turn it into an actual payment.
    private func billPhotoBubble(_ photo: ChatPayBillPhoto) -> some View {
        Button {
            if photo.isMine, case .attached = photo.status { payingPhoto = photo }
        } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(.fileText, .fill, size: 20).foregroundStyle(BColor.accent)
                    .frame(width: 40, height: 40).background(BColor.background, in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: photo.filename).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    switch photo.status {
                    case .attached: Text(photo.isMine ? "Tap to pay this bill" : "Waiting to be paid").bFont(.caption).foregroundStyle(BColor.textSecondary)
                    case .paid(let reference): Text("Paid · \(reference)").bFont(.caption).foregroundStyle(BColor.success)
                    }
                }
                Spacer(minLength: 0)
                if photo.isMine, case .attached = photo.status { Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary) }
            }
            .padding(BSpacing.sm)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .frame(maxWidth: 280, alignment: photo.isMine ? .trailing : .leading)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .frame(maxWidth: .infinity, alignment: photo.isMine ? .trailing : .leading)
    }

    /// #39: a real recording, played back in place.
    private func voiceNoteBubble(_ note: ChatPayVoiceNote) -> some View {
        let playing = recorder.state == .playing(id: note.id)
        return Button { recorder.togglePlayback(note) } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(playing ? .x : .paperPlaneTilt, .fill, size: 16).foregroundStyle(note.isMine ? BColor.onInk : BColor.onAccent)
                    .frame(width: 32, height: 32).background(note.isMine ? BColor.background.opacity(0.2) : BColor.accent, in: Circle())
                Capsule().fill((note.isMine ? BColor.onInk : BColor.textSecondary).opacity(0.4)).frame(width: 90, height: 3)
                Text(Self.durationText(note.duration)).bFont(.caption).monospacedDigit()
                    .foregroundStyle(note.isMine ? BColor.onInk.opacity(0.8) : BColor.textSecondary)
            }
            .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
            .background(note.isMine ? BColor.ink : BColor.surface, in: bubbleShape(mine: note.isMine))
            .frame(maxWidth: 220, alignment: note.isMine ? .trailing : .leading)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text("Voice note, \(Self.durationText(note.duration))"))
        .accessibilityAddTraits(.isButton)
        .frame(maxWidth: .infinity, alignment: note.isMine ? .trailing : .leading)
    }

    private static func durationText(_ duration: TimeInterval) -> String {
        let seconds = Int(duration.rounded())
        return String(format: "0:%02d", seconds)
    }

    /// The corner nearest the sender is squared, the way iMessage/WhatsApp
    /// bubbles read as speech rather than a plain alert box.
    private func bubbleShape(mine: Bool) -> some Shape {
        UnevenRoundedRectangle(topLeadingRadius: mine ? BRadius.md : BRadius.sm, bottomLeadingRadius: BRadius.md, bottomTrailingRadius: BRadius.md, topTrailingRadius: mine ? BRadius.sm : BRadius.md)
    }

    /// The live-updating card from #37: same tone/status vocabulary as Activity.
    private func transferBubble(_ card: ChatPayTransferCard) -> some View {
        let transfer = model.liveTransfers[card.transferID]
        return Button { if let transfer { onOpenTransfer(transfer) } } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(.paperPlaneTilt, .fill, size: 20).foregroundStyle(BColor.accent)
                    .frame(width: 40, height: 40).background(BColor.background, in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(transfer?.receive.formatted(in: locale) ?? String(localized: "Transfer", locale: locale))
                        .bFont(.headline).foregroundStyle(BColor.textPrimary)
                    if let transfer { StatusPill(status: transfer.status) }
                }
                Spacer(minLength: 0)
                Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary)
            }
            .padding(BSpacing.sm)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .frame(maxWidth: 280, alignment: card.isMine ? .trailing : .leading)
        }
        .buttonStyle(.plain)
        .disabled(transfer == nil)
        .accessibilityElement(children: .combine)
        .frame(maxWidth: .infinity, alignment: card.isMine ? .trailing : .leading)
    }

    /// #38: approve opens Send prefilled and still requires the sender's own
    /// confirm there — nothing here ever moves money by itself.
    private func requestBubble(_ request: ChatPayMoneyRequest) -> some View {
        VStack(alignment: request.isMine ? .trailing : .leading, spacing: BSpacing.xs) {
            HStack(spacing: BSpacing.sm) {
                Ph(.arrowUUpLeft, .fill, size: 20).foregroundStyle(BColor.gold)
                    .frame(width: 40, height: 40).background(BColor.background, in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(request.isMine ? "You asked for \(request.amount.formatted(in: locale))" : "\(request.requesterName) asked for \(request.amount.formatted(in: locale))")
                        .bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(request.purpose.title).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: 0)
            }
            switch request.status {
            case .pending where !request.isMine:
                HStack(spacing: BSpacing.xs) {
                    Button { declining = request } label: {
                        Text("Decline").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary)
                            .frame(maxWidth: .infinity, minHeight: 40).background(BColor.background, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    Button { Task { await model.respond(to: request, approve: true) }; onApproveRequest?(request) } label: {
                        Text("Approve").bFont(.callout, weight: .semibold).foregroundStyle(BColor.onInk)
                            .frame(maxWidth: .infinity, minHeight: 40).background(BColor.ink, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            case .pending:
                Text("Waiting for an answer.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            case .approved:
                Label { Text("Approved") } icon: { Ph(.check, .bold, size: 12) }
                    .bFont(.caption, weight: .semibold).foregroundStyle(BColor.success)
            case .declined(let reason):
                VStack(alignment: .leading, spacing: 2) {
                    Label { Text("Declined") } icon: { Ph(.x, .bold, size: 12) }
                        .bFont(.caption, weight: .semibold).foregroundStyle(BColor.danger)
                    if let reason, !reason.isEmpty { Text(verbatim: reason).bFont(.caption).foregroundStyle(BColor.textSecondary) }
                }
            }
        }
        .padding(BSpacing.sm)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .frame(maxWidth: 280, alignment: request.isMine ? .trailing : .leading)
        .frame(maxWidth: .infinity, alignment: request.isMine ? .trailing : .leading)
        .accessibilityElement(children: .combine)
    }

    /// Its own bar, same convention as the header: a hairline above it marks
    /// where the conversation ends and the controls begin.
    private var composer: some View {
        VStack(spacing: 0) {
            Rectangle().fill(BColor.separator).frame(height: 0.5)
            HStack(alignment: .bottom, spacing: BSpacing.xs) {
                // This is Chat *Pay*: money, requests, and now bills, are one tap
                // away, in the same place an attachment button would sit elsewhere.
                Menu {
                    if let onSend { Button { onSend() } label: { Label { Text("Send money") } icon: { Ph(.paperPlaneTilt, .regular, size: 16) } } }
                    if model.recipientID != nil { Button { requesting = true } label: { Label { Text("Request money") } icon: { Ph(.arrowUUpLeft, .regular, size: 16) } } }
                    Button { Task { await model.attachBillPhoto() } } label: { Label { Text("Attach a bill photo") } icon: { Ph(.fileText, .regular, size: 16) } }
                } label: {
                    Ph(.plus, .bold, size: 20).foregroundStyle(BColor.accent)
                        .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                }
                .accessibilityLabel(Text("More ways to send"))
                .padding(.bottom, 4)
                TextField("Write a message", text: $model.draft, axis: .vertical)
                    .lineLimit(1...4).focused($focused).bFont(.body)
                    .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                    .background(BColor.background, in: RoundedRectangle(cornerRadius: BRadius.lg))
                    .overlay(RoundedRectangle(cornerRadius: BRadius.lg).strokeBorder(BColor.separator, lineWidth: 1))
                if model.canSend {
                    Button { Task { await model.sendDraft() } } label: {
                        Ph(.paperPlaneTilt, .fill, size: 18).foregroundStyle(BColor.onInk)
                            .frame(width: 36, height: 36).background(BColor.ink, in: Circle())
                    }
                    .accessibilityLabel(Text("Send message"))
                } else {
                    Button { Task { await recorder.startRecording() } } label: {
                        Ph(.microphone, .fill, size: 16).foregroundStyle(BColor.onInk)
                            .frame(width: 36, height: 36).background(BColor.ink, in: Circle())
                    }
                    .accessibilityLabel(Text("Record a voice note"))
                }
            }
            .padding(.horizontal, BSpacing.md).padding(.vertical, BSpacing.sm)
        }
        .background(BColor.surface)
    }

    /// Replaces the composer while recording — the only thing to do is stop
    /// or cancel, so nothing else competes for the thumb.
    private var recordingBar: some View {
        VStack(spacing: 0) {
            Rectangle().fill(BColor.separator).frame(height: 0.5)
            HStack(spacing: BSpacing.sm) {
                Button { recorder.cancelRecording() } label: {
                    Ph(.x, .bold, size: 16).foregroundStyle(BColor.danger)
                        .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                }
                .accessibilityLabel(Text("Cancel recording"))
                Circle().fill(BColor.danger).frame(width: 10, height: 10)
                if case .recording(let elapsed) = recorder.state {
                    Text(Self.durationText(elapsed)).bFont(.body).monospacedDigit().foregroundStyle(BColor.textPrimary)
                }
                Spacer(minLength: 0)
                Button {
                    if let (url, duration) = recorder.stopRecording() {
                        Task { await model.attachVoiceNote(fileURL: url, duration: duration) }
                    }
                } label: {
                    Ph(.check, .bold, size: 18).foregroundStyle(BColor.onInk)
                        .frame(width: 44, height: 44).background(BColor.ink, in: Circle())
                }
                .accessibilityLabel(Text("Stop and send"))
            }
            .padding(.horizontal, BSpacing.md).padding(.vertical, BSpacing.sm)
        }
        .background(BColor.surface)
    }
}

/// The bridge from a bill photo to an actual payment (#39 -> #30): pick the
/// biller, confirm the account name, and pay — the same rules as Pay a Bill.
private struct PayBillPhotoSheet: View {
    let photo: ChatPayBillPhoto
    let client: any BillPayClient
    let onPay: (Biller, String, String, BillQuote) async -> BillReceipt?
    @State private var billers: [Biller] = []
    @State private var biller: Biller?
    @State private var reference = ""
    @State private var confirmedName: String?
    @State private var checking = false
    @State private var amountText = ""
    @State private var paid = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Pay this bill").bFont(.title).foregroundStyle(BColor.textPrimary)
            if paid {
                Label { Text("Paid") } icon: { Ph(.check, .bold, size: 16) }.foregroundStyle(BColor.success)
            } else if let biller {
                Text(verbatim: biller.name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                if let confirmedName {
                    Text("Confirmed: \(confirmedName)").bFont(.callout).foregroundStyle(BColor.success)
                    TextField("Amount in birr", text: $amountText).keyboardType(.numberPad).bFont(.body)
                        .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    PrimaryButton("Pay \(client.quote(amount: .etb((Int64(amountText) ?? 0) * 100), from: .eur).pay.formatted(in: locale))") {
                        Task {
                            let quote = client.quote(amount: .etb((Int64(amountText) ?? 0) * 100), from: .eur)
                            if await onPay(biller, reference, confirmedName, quote) != nil { paid = true }
                        }
                    }
                    .disabled((Int64(amountText) ?? 0) <= 0)
                } else {
                    TextField(biller.referenceLabel, text: $reference).keyboardType(.numberPad).bFont(.body)
                        .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    PrimaryButton("Check name") {
                        checking = true
                        Task { confirmedName = try? await client.confirmName(biller: biller, reference: reference); checking = false }
                    }
                    .disabled(reference.filter(\.isNumber).count < 6 || checking)
                }
            } else {
                ForEach(billers) { item in
                    Button { biller = item } label: {
                        Text(verbatim: item.name).bFont(.body).foregroundStyle(BColor.textPrimary)
                            .frame(maxWidth: .infinity, alignment: .leading).frame(minHeight: 44)
                    }
                    .buttonStyle(.plain)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(BSpacing.lg).background(BColor.background)
        .task { billers = (try? await client.billers()) ?? [] }
    }
}

/// A one-line reason is optional but helpful: the requester finds out why, not just that.
private struct DeclineRequestSheet: View {
    let request: ChatPayMoneyRequest
    let locale: Locale
    let onDecline: (String?) async -> Void
    @State private var reason = ""
    @State private var working = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Decline \(request.amount.formatted(in: locale))?").bFont(.title).foregroundStyle(BColor.textPrimary)
            Text("\(request.requesterName) will see that you declined.").bFont(.callout).foregroundStyle(BColor.textSecondary)
            TextField("Add a reason (optional)", text: $reason, axis: .vertical)
                .lineLimit(2...4).bFont(.body)
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            Spacer(minLength: 0)
            PrimaryButton("Decline request", style: .secondary) {
                working = true
                Task { await onDecline(reason.isEmpty ? nil : reason); dismiss() }
            }
            .disabled(working)
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}

/// Asking someone in the thread for a specific amount and reason (#38).
private struct RequestMoneySheet: View {
    let onRequest: (Money, TransferPurpose) async -> Void
    @State private var amountText = ""
    @State private var purpose: TransferPurpose = .family
    @State private var working = false
    @Environment(\.dismiss) private var dismiss

    private var amount: Money { .eur((Int64(amountText) ?? 0) * 100) }
    private var canRequest: Bool { amount.minorUnits > 0 && !working }

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("Request money").bFont(.title).foregroundStyle(BColor.textPrimary)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text("Amount in euro").bFont(.caption).foregroundStyle(BColor.textSecondary)
                TextField("50", text: $amountText).keyboardType(.numberPad).bFont(.display).monospacedDigit()
                    .onChange(of: amountText) { _, new in amountText = String(new.filter(\.isNumber).prefix(5)) }
                    .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
            Picker("Purpose", selection: $purpose) {
                ForEach(TransferPurpose.allCases) { Text($0.title).tag($0) }
            }
            .pickerStyle(.menu).tint(BColor.accent)
            Spacer(minLength: 0)
            PrimaryButton("Send request") {
                working = true
                Task { await onRequest(amount, purpose); dismiss() }
            }
            .disabled(!canRequest)
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}
