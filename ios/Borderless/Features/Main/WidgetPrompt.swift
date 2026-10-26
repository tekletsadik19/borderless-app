import BorderlessUI
import SwiftUI
import WidgetKit

/// When to suggest the rate widget. iOS has no API to add a widget for the
/// user, so the app can only notice it is missing and say how.
enum WidgetPromptPolicy {
    static let kind = "app.borderless.rate"
    static let defaultsKey = "widgetPromptLastShown"
    /// How long to leave someone alone after showing the prompt.
    static let cooldown: TimeInterval = 30 * 24 * 60 * 60

    static func shouldPrompt(installed: Bool, lastShown: Date?, now: Date = .now) -> Bool {
        guard !installed else { return false }
        guard let lastShown else { return true }
        return now.timeIntervalSince(lastShown) >= cooldown
    }

    /// True when any Home Screen or Lock Screen instance of the rate widget exists.
    static func isInstalled() async -> Bool {
        await withCheckedContinuation { continuation in
            WidgetCenter.shared.getCurrentConfigurations { result in
                switch result {
                case .success(let configurations): continuation.resume(returning: configurations.contains { $0.kind == kind })
                case .failure: continuation.resume(returning: true) // can't tell: don't nag
                }
            }
        }
    }

    @MainActor static func evaluate(defaults: UserDefaults = .standard) async -> Bool {
        let args = ProcessInfo.processInfo.arguments
        #if DEBUG
        if args.contains("-DEBUG_WIDGET_PROMPT") { return true }
        // UI tests drive Home directly; a sheet over it would get in the way.
        if args.contains("-UITEST_FAKE_PERMISSIONS") { return false }
        #endif
        let lastShown = defaults.object(forKey: defaultsKey) as? Date
        return shouldPrompt(installed: await isInstalled(), lastShown: lastShown)
    }

    static func markShown(defaults: UserDefaults = .standard) {
        defaults.set(Date.now, forKey: defaultsKey)
    }
}

/// How to put the rate widget on the Home Screen: offered once on Home when
/// it isn't there, and again from Settings, as a dialog (see `widgetDialog`). iOS gives apps no way to add a
/// widget themselves, so this shows exactly what to look for and what to tap.
struct WidgetPromptView: View {
    let onDone: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static let steps: [LocalizedStringKey] = [
        "Touch and hold an empty spot on your Home Screen.",
        "Tap the + button at the top left and search for Borderless.",
        "Pick Exchange rate, swipe to the wide one and tap Add Widget.",
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            preview
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                Text("Keep the rate on your Home Screen").bFont(.title).foregroundStyle(BColor.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                Text("See today's euro to birr rate without opening the app. Tap it to start a send.")
                    .bFont(.body).foregroundStyle(BColor.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            steps
            VStack(spacing: BSpacing.xs) {
                PrimaryButton("Got it", action: onDone)
                Button(action: onDone) {
                    Text("Not now").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.plain)
            }
        }
    }

    /// The real widget, drawn by the same view the Home Screen uses, so what
    /// people look for is exactly what they get.
    private var preview: some View {
        GeometryReader { proxy in
            let scale = min(1, proxy.size.width / 338)
            RateWidgetContent(entry: RateEntry(date: .now, rate: RateSource.current()), family: .systemMedium)
                .padding(16)
                .frame(width: 338, height: 158)
                .background(RateWidgetBackground())
                .clipShape(RoundedRectangle(cornerRadius: 26))
                .overlay(RoundedRectangle(cornerRadius: 26).strokeBorder(BColor.separator, lineWidth: 1))
                .shadow(color: BColor.ink.opacity(0.12), radius: 14, y: 8)
                .scaleEffect(scale, anchor: .top)
                .frame(width: proxy.size.width, height: 158 * scale, alignment: .top)
        }
        .aspectRatio(338.0 / 158.0, contentMode: .fit)
        .frame(maxWidth: 338)
        .frame(maxWidth: .infinity)
        .accessibilityHidden(true)
    }

    /// The three steps take turns lighting up, a slow nudge through the order.
    private var steps: some View {
        TimelineView(.periodic(from: .now, by: 1.8)) { context in
            let active = reduceMotion ? -1 : Int(context.date.timeIntervalSinceReferenceDate / 1.8) % Self.steps.count
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                ForEach(Array(Self.steps.enumerated()), id: \.offset) { index, text in
                    step(index + 1, text, lit: index == active)
                }
            }
            .animation(.easeInOut(duration: 0.35), value: active)
        }
    }

    private func step(_ number: Int, _ text: LocalizedStringKey, lit: Bool) -> some View {
        HStack(alignment: .center, spacing: BSpacing.sm) {
            Text(verbatim: "\(number)").bFont(.callout, weight: .bold)
                .foregroundStyle(lit ? BColor.onAccent : BColor.accent)
                .frame(width: 30, height: 30)
                .background(lit ? AnyShapeStyle(BGradient.accent) : AnyShapeStyle(BColor.accent.opacity(0.12)), in: Circle())
            Text(text).bFont(.callout).foregroundStyle(lit ? BColor.textPrimary : BColor.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .combine)
    }
}

/// The guide as a centred dialog over a dimmed screen. A full-screen cover
/// with a clear background, so it also sits over the tab bar; the card fades
/// and scales in rather than sliding up like a sheet.
private struct WidgetDialogModifier: ViewModifier {
    @Binding var isPresented: Bool

    func body(content: Content) -> some View {
        content.fullScreenCover(isPresented: $isPresented) {
            WidgetDialog(close: { withTransaction(Transaction(animation: nil)) { isPresented = false } })
                .presentationBackground(.clear)
        }
    }
}

private struct WidgetDialog: View {
    let close: () -> Void
    @State private var appeared = false

    var body: some View {
        ZStack {
            Color.black.opacity(appeared ? 0.5 : 0).ignoresSafeArea()
                .onTapGesture(perform: dismiss)
                .accessibilityHidden(true)
            ScrollView {
                WidgetPromptView(onDone: dismiss)
                    .padding(BSpacing.md)
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollIndicators(.hidden)
            .frame(maxWidth: 380)
            .fixedSize(horizontal: false, vertical: true)
            .background(BColor.background, in: RoundedRectangle(cornerRadius: BRadius.lg + 6))
            .shadow(color: .black.opacity(0.25), radius: 30, y: 12)
            .padding(.horizontal, BSpacing.md)
            .padding(.vertical, BSpacing.lg)
            .scaleEffect(appeared ? 1 : 0.92)
            .opacity(appeared ? 1 : 0)
            .accessibilityAddTraits(.isModal)
        }
        .onAppear { withAnimation(.spring(response: 0.35, dampingFraction: 0.85)) { appeared = true } }
    }

    private func dismiss() {
        withAnimation(.easeIn(duration: 0.18)) { appeared = false }
        Task { try? await Task.sleep(for: .milliseconds(180)); close() }
    }
}

extension View {
    func widgetDialog(isPresented: Binding<Bool>) -> some View {
        modifier(WidgetDialogModifier(isPresented: isPresented))
    }
}
