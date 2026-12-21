import BorderlessNetworking
import BorderlessUI
import ExyteChat
import SwiftUI

// The app has its own `ChatView` (support chat); the library's types are named explicitly.
private typealias LibMessage = ExyteChat.Message
private typealias LibUser = ExyteChat.User

/// One conversation (#36/#37): text, voice notes and live payment cards.
///
/// The message list, composer, keyboard handling and voice recording come from
/// ExyteChat. The payment cards (transfers, requests, bill photos) are ours and
/// are dropped into the list through its `messageBuilder`.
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
    @State private var declining: ChatPayMoneyRequest?
    @State private var requesting = false
    @State private var payingPhoto: ChatPayBillPhoto?

    private var title: String { model.thread?.displayName ?? fallbackTitle }
    private var isGroup: Bool { model.thread?.isGroup ?? false }
    private var messages: [ChatPayMessage] { model.thread?.messages ?? [] }

    var body: some View {
        VStack(spacing: 0) {
            header
            conversation
        }
        .background(BColor.background)
        .task { await model.load() }
        .onDisappear { model.stopWatching() }
        .sheet(item: $declining) { request in
            DeclineRequestSheet(request: request, locale: locale) { reason in
                await model.respond(to: request, approve: false, reason: reason)
            }
            .presentationDetents([.height(470)])
        }
        .sheet(isPresented: $requesting) {
            RequestMoneySheet(person: title) { amount, purpose in
                await model.requestMoney(amount: amount, purpose: purpose)
            }
            .presentationDetents([.large])
        }
        .sheet(item: $payingPhoto) { photo in
            PayBillPhotoSheet(photo: photo, client: model.bills) { biller, reference, name, quote in
                await model.payBillPhoto(photo, biller: biller, reference: reference, confirmedName: name, quote: quote)
            }
        }
    }

    // MARK: Header

    /// Sits on the screen's own background (no bar, no rule), like the rest of
    /// the app: back, who it is, and one quiet action.
    private var header: some View {
        HStack(spacing: BSpacing.xs) {
            Button { dismiss() } label: {
                Ph(.caretLeft, .bold, size: 20).foregroundStyle(BColor.textPrimary)
                    .frame(width: 40, height: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain).accessibilityLabel(Text("Close"))
            avatar(title, group: isGroup, size: 40)
            VStack(alignment: .leading, spacing: 1) {
                Text(verbatim: title).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                if isGroup {
                    Text("\((model.thread?.participantIDs.count ?? 0)) people").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
            }
            Spacer(minLength: 0)
            if let onSend {
                Button(action: onSend) {
                    Ph(.paperPlaneTilt, .fill, size: 18).foregroundStyle(BColor.accent)
                        .frame(width: 40, height: 40).background(BColor.surface, in: Circle())
                }
                .buttonStyle(.plain).accessibilityLabel(Text("Send money"))
            }
        }
        .padding(.leading, BSpacing.sm).padding(.trailing, BSpacing.lg)
        .frame(height: BSize.topBar)
        .background(BColor.background)
    }

    private func avatar(_ name: String, group: Bool, size: CGFloat) -> some View {
        Group {
            if group {
                Ph(.users, .fill, size: size * 0.48).foregroundStyle(BColor.accent)
            } else {
                Text(verbatim: ActivityFormat.initials(name)).bFont(.callout, weight: .semibold).foregroundStyle(BColor.accent)
            }
        }
        .frame(width: size, height: size)
        .background(BColor.background, in: Circle())
        .overlay(Circle().strokeBorder(BColor.separator, lineWidth: 1))
        .accessibilityHidden(true)
    }

    // MARK: Conversation

    private var conversation: some View {
        ExyteChat.ChatView(
            messages: libraryMessages,
            didSendMessage: { draft in send(draft) },
            messageBuilder: { params in
                if let original = messages.first(where: { $0.id == params.message.id }), params.message.customData["card"] != nil {
                    paymentRow(original)
                } else {
                    params.defaultMessageView()
                }
            }
        )
        .setAvailableInputs([.text, .audio])
        .showMessageMenuOnLongPress(false)
        .showAvatar(isGroup)
        .showUsername(isGroup)
        .avatarBuilder { user in avatar(user.name, group: false, size: 28) }
        .localization(Self.localization)
        .keyboardDismissMode(.interactive)
        .betweenListAndInputViewBuilder { accessoryBar }
        .overlay { if messages.isEmpty && !model.recipientIsTyping { emptyState } }
        .chatTheme(Self.theme)
    }

    private func send(_ draft: DraftMessage) {
        if let recording = draft.recording, let url = recording.url {
            Task { await model.attachVoiceNote(fileURL: url, duration: recording.duration) }
        } else if !draft.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            model.draft = draft.text
            Task { await model.sendDraft() }
        }
    }

    /// Our thread, in the library's shape. Payment items carry a marker so
    /// `messageBuilder` can swap in their cards.
    private var libraryMessages: [LibMessage] {
        let me = LibUser(id: "me", name: String(localized: "You", locale: locale), avatarURL: nil, isCurrentUser: true)
        func other(_ name: String?) -> LibUser { LibUser(id: name ?? title, name: name ?? title, avatarURL: nil, isCurrentUser: false) }
        return messages.map { message in
            let user = message.isMine ? me : other(message.senderName)
            switch message {
            case .text(let text):
                let status: LibMessage.Status? = message.isMine ? (text.delivery == .sending ? .sending : .sent) : nil
                return LibMessage(id: text.id, user: user, status: status, createdAt: text.sentAt, text: text.body)
            case .voiceNote(let note):
                return LibMessage(id: note.id, user: user, status: message.isMine ? .sent : nil, createdAt: note.sentAt,
                                  recording: Recording(duration: note.duration, waveformSamples: VoiceWaveform.samples(for: note.fileURL), url: note.fileURL))
            case .transferCard, .moneyRequest, .billPhoto:
                return LibMessage(id: message.id, user: user, createdAt: message.sentAt, customData: ["card": true])
            }
        }
    }

    /// A blank thread reads as broken, not new.
    private var emptyState: some View {
        VStack(spacing: BSpacing.sm) {
            avatar(title, group: isGroup, size: 72)
            Text("Say hello to \(title)").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Messages and transfers with \(title) show up here.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
        }
        .padding(.horizontal, BSpacing.xl)
        .padding(.bottom, 140)
        .allowsHitTesting(false)
    }

    // MARK: Above the composer

    /// Typing dots, then the payment shortcuts. This is Chat *Pay*: money is
    /// one tap from the composer, not buried in an attachment menu.
    private var accessoryBar: some View {
        VStack(spacing: 0) {
            if model.recipientIsTyping {
                HStack(spacing: 4) {
                    ForEach(0..<3, id: \.self) { _ in Circle().fill(BColor.textSecondary).frame(width: 6, height: 6) }
                }
                .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                .background(BColor.surface, in: Capsule())
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, BSpacing.md).padding(.bottom, BSpacing.xs)
                .accessibilityLabel(Text("Typing"))
            }
            ScrollView(.horizontal) {
                HStack(spacing: BSpacing.xs) {
                    if let onSend { chip("Send money", icon: .paperPlaneTilt, prominent: true, action: onSend) }
                    if model.recipientID != nil { chip("Request money", icon: .arrowUUpLeft) { requesting = true } }
                    chip("Bill photo", icon: .fileText) { Task { await model.attachBillPhoto() } }
                }
                .padding(.horizontal, BSpacing.md)
            }
            .scrollIndicators(.hidden)
            .padding(.vertical, BSpacing.xs)
        }
        .background(BColor.background)
    }

    private func chip(_ title: LocalizedStringKey, icon: PhIcon, prominent: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: BSpacing.xxs + 2) {
                Ph(icon, prominent ? .fill : .regular, size: 14)
                Text(title).bFont(.callout, weight: .semibold)
            }
            .foregroundStyle(prominent ? BColor.onAccent : BColor.textPrimary)
            .padding(.horizontal, BSpacing.sm + 2)
            .frame(minHeight: 36)
            .background(prominent ? AnyShapeStyle(BGradient.accent) : AnyShapeStyle(BColor.surface), in: Capsule())
        }
        .buttonStyle(.plain)
    }

    // MARK: Payment cards

    @ViewBuilder private func paymentRow(_ message: ChatPayMessage) -> some View {
        Group {
            switch message {
            case .transferCard(let card): transferCard(card)
            case .moneyRequest(let request): requestCard(request)
            case .billPhoto(let photo): billCard(photo)
            case .text, .voiceNote: EmptyView()
            }
        }
        .frame(maxWidth: .infinity, alignment: message.isMine ? .trailing : .leading)
        .padding(.horizontal, BSpacing.md)
        .padding(.vertical, BSpacing.xxs)
    }

    /// One flat card for everything payment-related in the thread: no border, no
    /// shadow, just a white surface that sits on the page.
    private func flatCard<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) { content() }
            .padding(BSpacing.md)
            .frame(width: 296, alignment: .leading)
            .background(Self.cardBackground, in: RoundedRectangle(cornerRadius: BRadius.lg))
    }

    /// Icon, what it is, when, and (right) where it stands.
    private func cardHeader<Trailing: View>(icon: PhIcon, title: Text, subtitle: Text, @ViewBuilder trailing: () -> Trailing) -> some View {
        HStack(spacing: BSpacing.sm) {
            Ph(icon, .bold, size: 14).foregroundStyle(BColor.accent)
                .frame(width: 32, height: 32).background(BColor.accent.opacity(0.12), in: Circle())
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 0) {
                title.bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary).lineLimit(1)
                subtitle.bFont(.caption).foregroundStyle(BColor.textSecondary).lineLimit(1)
            }
            Spacer(minLength: BSpacing.xs)
            trailing()
        }
    }

    /// The live card from #37: same status vocabulary as Activity. Tap for the receipt.
    private func transferCard(_ card: ChatPayTransferCard) -> some View {
        let transfer = model.liveTransfers[card.transferID]
        return Button { if let transfer { onOpenTransfer(transfer) } } label: {
            flatCard {
                cardHeader(icon: .paperPlaneTilt,
                           title: Text(card.isMine ? "You sent" : "Transfer"),
                           subtitle: Text(card.sentAt, style: .time)) {
                    if let transfer { StatusPill(status: transfer.status) }
                }
                if let transfer {
                    requestAmount(transfer.send)
                    HStack(spacing: BSpacing.xxs) {
                        Text("\(title) receives \(transfer.receive.formatted(in: locale))")
                            .bFont(.callout).foregroundStyle(BColor.textSecondary).lineLimit(1)
                        Spacer(minLength: 0)
                        Ph(.caretRight, .bold, size: 11).foregroundStyle(BColor.textSecondary)
                    }
                } else {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 56)
                }
            }
        }
        .buttonStyle(.plain)
        .disabled(transfer == nil)
        .accessibilityElement(children: .combine)
    }

    /// #38: approving opens Send prefilled and still requires the sender's own
    /// confirm there. Nothing here ever moves money by itself.
    ///
    /// Compact on purpose: who and why on one line, the amount, and the one
    /// decision. Nothing else until there is something to say.
    private func requestCard(_ request: ChatPayMoneyRequest) -> some View {
        flatCard {
            cardHeader(icon: request.isMine ? .arrowUUpLeft : .user,
                       title: Text(request.isMine ? "You asked for" : "\(request.requesterName) asked for"),
                       subtitle: Text("\(Text(request.purpose.title)) · \(Text(request.sentAt, style: .time))")) {
                requestChip(request)
            }

            requestAmount(request.amount)

            if case .declined(let reason) = request.status, let reason, !reason.isEmpty {
                Text(verbatim: "“\(reason)”").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }

            if case .pending = request.status, !request.isMine {
                HStack(spacing: BSpacing.xs) {
                    Button { declining = request } label: {
                        Text("Decline").bFont(.headline).foregroundStyle(BColor.textSecondary)
                            .padding(.horizontal, BSpacing.sm).frame(minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Button { Task { await model.respond(to: request, approve: true) }; onApproveRequest?(request) } label: {
                        Text("Pay \(request.amount.formatted(in: locale))").bFont(.headline).foregroundStyle(BColor.onAccent)
                            .lineLimit(1).minimumScaleFactor(0.8)
                            .frame(maxWidth: .infinity, minHeight: 44).background(BGradient.accent, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .accessibilityElement(children: .contain)
    }

    /// Big whole units, quieter cents: the figure reads at a glance.
    private func requestAmount(_ amount: Money) -> some View {
        let text = amount.formatted(in: locale)
        let separator = locale.decimalSeparator ?? "."
        let split = text.range(of: separator, options: .backwards).flatMap { range -> (String, String)? in
            let fraction = text[range.lowerBound...]
            return fraction.count <= 3 ? (String(text[..<range.lowerBound]), String(fraction)) : nil
        }
        return HStack(alignment: .firstTextBaseline, spacing: 1) {
            Text(verbatim: split?.0 ?? text).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
            if let fraction = split?.1 { Text(verbatim: fraction).bFont(.headline).foregroundStyle(BColor.textSecondary) }
        }
        .monospacedDigit().lineLimit(1).minimumScaleFactor(0.6)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: text))
    }

    private func requestTint(_ request: ChatPayMoneyRequest) -> Color {
        switch request.status {
        case .pending where request.isMine: BColor.textSecondary
        case .pending: BColor.accent
        case .approved: BColor.success
        case .declined: BColor.danger
        }
    }

    /// Where the request stands, in one glance.
    private func requestChip(_ request: ChatPayMoneyRequest) -> some View {
        let (title, icon): (LocalizedStringKey, PhIcon) = switch request.status {
        case .pending where request.isMine: ("Waiting", .clock)
        case .pending: ("Open", .clock)
        case .approved: ("Approved", .check)
        case .declined: ("Declined", .x)
        }
        let tint = requestTint(request)
        return HStack(spacing: 4) {
            Ph(icon, icon == .clock ? .fill : .bold, size: 11)
            Text(title).bFont(.caption, weight: .semibold)
        }
        .foregroundStyle(request.isMine && request.status == .pending ? BColor.textSecondary : tint)
        .padding(.horizontal, BSpacing.sm).frame(minHeight: 26)
        .background(tint.opacity(0.12), in: Capsule())
    }

    /// White on light, the surface tone on dark: a card that lifts off the thread.
    private static var cardBackground: Color {
        Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(red: 0.11, green: 0.118, blue: 0.133, alpha: 1) : .white })
    }

    /// #39: a simulated attachment; tapping it (mine, unpaid) opens the real
    /// #30 bill-pay flow to turn it into an actual payment.
    private func billCard(_ photo: ChatPayBillPhoto) -> some View {
        let payable = photo.isMine && photo.status == .attached
        return Button { if payable { payingPhoto = photo } } label: {
            flatCard {
                cardHeader(icon: .fileText, title: Text("Bill photo"), subtitle: Text(photo.sentAt, style: .time)) {
                    switch photo.status {
                    case .attached:
                        chip("Unpaid", tint: BColor.textSecondary)
                    case .paid:
                        chip("Paid", tint: BColor.success)
                    }
                }
                Text(verbatim: photo.filename).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                HStack {
                    switch photo.status {
                    case .attached: Text(photo.isMine ? "Tap to pay this bill" : "Waiting to be paid").bFont(.callout).foregroundStyle(payable ? BColor.accent : BColor.textSecondary)
                    case .paid(let reference): Text("Paid · \(reference)").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    }
                    Spacer(minLength: 0)
                    if payable { Ph(.caretRight, .bold, size: 11).foregroundStyle(BColor.accent) }
                }
            }
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
    }

    private func chip(_ title: LocalizedStringKey, tint: Color) -> some View {
        Text(title).bFont(.caption, weight: .semibold).foregroundStyle(tint)
            .padding(.horizontal, BSpacing.sm).frame(minHeight: 26)
            .background(tint.opacity(0.12), in: Capsule())
    }

    // MARK: Look

    private static var theme: ChatTheme {
        ChatTheme(colors: .init(
            mainBG: BColor.background,
            mainTint: BColor.accent,
            mainText: BColor.textPrimary,
            mainCaptionText: BColor.textSecondary,
            messageMyBG: BColor.accent,
            messageReadStatus: BColor.onAccent,
            messageMyText: BColor.onAccent,
            messageMyTimeText: BColor.onAccent.opacity(0.75),
            messageFriendBG: BColor.surface,
            messageFriendText: BColor.textPrimary,
            messageFriendTimeText: BColor.textSecondary,
            messageSystemBG: BColor.surface,
            messageSystemText: BColor.textPrimary,
            messageSystemTimeText: BColor.textSecondary,
            inputBG: BColor.surface,
            inputText: BColor.textPrimary,
            inputPlaceholderText: BColor.textSecondary,
            inputSignatureBG: BColor.surface,
            inputSignatureText: BColor.textPrimary,
            inputSignaturePlaceholderText: BColor.textSecondary,
            menuBG: BColor.surface,
            menuText: BColor.textPrimary,
            menuTextDelete: BColor.danger,
            statusError: BColor.danger,
            statusGray: BColor.textSecondary,
            sendButtonBackground: BColor.accent,
            recordDot: BColor.danger
        ))
    }

    private static var localization: ChatLocalization {
        var strings = ChatLocalization.defaultLocalization
        strings.inputPlaceholder = String(localized: "Write a message")
        strings.cancelButtonText = String(localized: "Cancel")
        strings.waitingForNetwork = String(localized: "Waiting for network")
        strings.recordingText = String(localized: "Recording…")
        return strings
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
    @State private var quote: BillQuote?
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
                    PrimaryButton(quote.map { "Pay \($0.pay.formatted(in: locale))" } ?? "Pay") {
                        Task {
                            guard let quote else { return }
                            if await onPay(biller, reference, confirmedName, quote) != nil { paid = true }
                        }
                    }
                    .disabled((Int64(amountText) ?? 0) <= 0 || quote == nil)
                    .task(id: amountText) {
                        quote = nil
                        let birr = Int64(amountText) ?? 0
                        guard birr > 0 else { return }
                        try? await Task.sleep(for: .milliseconds(250))
                        if !Task.isCancelled { quote = try? await client.quote(amount: .etb(birr * 100), from: .eur) }
                    }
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

/// Quick reasons first, because most people answer in two taps; free text for the rest.
private struct DeclineRequestSheet: View {
    let request: ChatPayMoneyRequest
    let locale: Locale
    let onDecline: (String?) async -> Void
    @State private var reason = ""
    @State private var working = false
    @Environment(\.dismiss) private var dismiss

    private static let quickReasons: [LocalizedStringKey] = ["Not now", "Wrong amount", "I'll call you"]
    private static let quickTexts = ["Not now", "Wrong amount", "I'll call you"]

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text("Decline \(request.amount.formatted(in: locale))?").bFont(.title).foregroundStyle(BColor.textPrimary)
                Text("\(request.requesterName) will see that you declined.").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            HStack(spacing: BSpacing.xs) {
                ForEach(Array(Self.quickTexts.enumerated()), id: \.offset) { index, text in
                    let selected = reason == text
                    Button { reason = selected ? "" : text } label: {
                        Text(Self.quickReasons[index]).bFont(.callout)
                            .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                            .lineLimit(1).minimumScaleFactor(0.8)
                            .padding(.horizontal, BSpacing.sm).frame(minHeight: 40)
                            .background(selected ? BColor.ink : BColor.surface, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
            TextField("Add a reason (optional)", text: $reason, axis: .vertical)
                .lineLimit(2...3).bFont(.body)
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            Spacer(minLength: 0)
            Button {
                working = true
                Task { await onDecline(reason.trimmingCharacters(in: .whitespaces).isEmpty ? nil : reason); dismiss() }
            } label: {
                Text("Decline request").bFont(.headline).foregroundStyle(BColor.onAccent)
                    .frame(maxWidth: .infinity, minHeight: BSize.button).background(BColor.danger, in: Capsule())
            }
            .buttonStyle(.plain)
            .disabled(working)
            Button { dismiss() } label: {
                Text("Cancel").bFont(.headline).foregroundStyle(BColor.textSecondary)
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.plain)
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}

/// Asking someone in the thread for a specific amount and reason (#38):
/// the amount is the hero, the reason is a tap, and the button says what happens.
private struct RequestMoneySheet: View {
    let person: String
    let onRequest: (Money, TransferPurpose) async -> Void
    @State private var amountText = ""
    @State private var purpose: TransferPurpose = .family
    @State private var working = false
    @FocusState private var focused: Bool
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    private var amount: Money { .eur((Int64(amountText) ?? 0) * 100) }
    private var canRequest: Bool { amount.minorUnits > 0 && !working }

    var body: some View {
        VStack(spacing: BSpacing.lg) {
            VStack(spacing: BSpacing.xxs) {
                Text("Request money").bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text("From \(person)").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            .padding(.top, BSpacing.xs)

            HStack(alignment: .firstTextBaseline, spacing: 4) {
                Text(verbatim: "€").bFont(.display).foregroundStyle(amountText.isEmpty ? BColor.textSecondary.opacity(0.4) : BColor.textPrimary)
                TextField("0", text: $amountText)
                    .keyboardType(.numberPad).focused($focused)
                    .bFont(.hero).monospacedDigit().multilineTextAlignment(.center)
                    .fixedSize()
                    .onChange(of: amountText) { _, new in amountText = String(new.filter(\.isNumber).prefix(5)) }
                    .accessibilityLabel(Text("Amount in euro"))
            }
            .frame(maxWidth: .infinity)

            VStack(alignment: .leading, spacing: BSpacing.xs) {
                Text("What's it for?").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 110), spacing: BSpacing.xs)], alignment: .leading, spacing: BSpacing.xs) {
                    ForEach(TransferPurpose.allCases) { item in
                        let selected = purpose == item
                        Button { purpose = item } label: {
                            Text(item.title).bFont(.callout)
                                .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                                .lineLimit(1).minimumScaleFactor(0.8)
                                .frame(maxWidth: .infinity, minHeight: 40)
                                .background(selected ? BColor.ink : BColor.surface, in: Capsule())
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(selected ? .isSelected : [])
                    }
                }
            }
            Spacer(minLength: 0)
            PrimaryButton(canRequest ? "Request \(amount.formatted(in: locale))" : "Request money") {
                working = true
                Task { await onRequest(amount, purpose); dismiss() }
            }
            .disabled(!canRequest)
        }
        .padding(.horizontal, BSpacing.lg).padding(.bottom, BSpacing.md)
        .background(BColor.background)
        .onAppear { focused = true }
    }
}
