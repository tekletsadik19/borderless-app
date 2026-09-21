import BorderlessNetworking
import BorderlessUI
import Observation
import SwiftUI

@MainActor @Observable
final class TrustedDevicesViewModel {
    private(set) var devices: [SecurityDevice] = []
    private(set) var isLoading = true
    private(set) var failed = false
    private let client: any AccountSecurityClient

    init(client: any AccountSecurityClient) { self.client = client }

    func load() async {
        do { devices = try await client.state().devices; failed = false } catch { failed = true }
        isLoading = false
    }

    func remove(_ device: SecurityDevice) async {
        do { try await client.removeDevice(id: device.id); await load() } catch { failed = true }
    }
}

/// Trusted devices (#22): every phone signed in to the account, with the
/// last time it was used and a way to sign one out at once.
struct TrustedDevicesView: View {
    @State private var model: TrustedDevicesViewModel
    @State private var removing: SecurityDevice?
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    init(client: any AccountSecurityClient) { _model = State(initialValue: TrustedDevicesViewModel(client: client)) }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                HStack {
                    ScreenHeading("Trusted devices")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                }
                Text("These devices can open your account. If you don't recognise one, remove it and it is signed out straight away.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                if model.failed { Text("We couldn't reach the server. Try again in a moment.").bFont(.callout).foregroundStyle(BColor.danger) }
                ForEach(model.devices) { device in row(device) }
                Text("We alert you when a new device signs in.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
        .task { await model.load() }
        .confirmationDialog("Remove this device?", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), titleVisibility: .visible) {
            Button("Remove device", role: .destructive) { if let device = removing { Task { await model.remove(device) } } }
            Button("Keep it", role: .cancel) {}
        } message: { Text("It is signed out immediately. To use it again, sign in with a new code.") }
    }

    private func row(_ device: SecurityDevice) -> some View {
        HStack(spacing: BSpacing.sm) {
            Ph(device.isCurrent ? .shieldCheck : .lock, .fill, size: 22)
                .foregroundStyle(device.isCurrent ? BColor.success : BColor.accent)
                .frame(width: 44, height: 44).background(BColor.background, in: Circle()).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: device.name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(device.isCurrent ? "Using now" : "Last used \(device.lastUsed.formatted(.relative(presentation: .named).locale(locale)))")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: BSpacing.xs)
            if device.isCurrent {
                Text("This device").bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.success)
            } else {
                Button { removing = device } label: {
                    Text("Remove").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.danger).frame(minHeight: 44)
                }
                .buttonStyle(.plain)
            }
        }
        .cardStyle()
        .accessibilityElement(children: .combine)
    }
}
