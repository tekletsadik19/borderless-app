import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Settings' "Verify your identity" row and the Home banner both used to
/// open a bare "Coming soon" sheet (#21). This is the real destination:
/// what verification unlocks, a way back into the KYC flow, and name
/// editing — locked behind re-verification once the name is confirmed,
/// so a change can't silently outrun what was actually checked.
struct ProfileEditView: View {
    let model: AppModel
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool
    @State private var firstName = ""
    @State private var lastName = ""
    @State private var confirmsEditWhileVerified = false
    @State private var reVerify: ReVerifyViewModel?

    private var session: StoredSession? { model.session }
    private var verification: VerificationStatus { session?.verification ?? .notStarted }
    private var nameChanged: Bool {
        firstName.trimmingCharacters(in: .whitespaces) != (session?.firstName ?? "")
            || lastName.trimmingCharacters(in: .whitespaces) != (session?.lastName ?? "")
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    statusCard
                    nameSection
                }
                .padding(.horizontal, BSpacing.lg)
                .padding(.vertical, BSpacing.lg)
            }
            .background(BColor.background)
            .navigationTitle(Text("Your details"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
        }
        .onAppear {
            firstName = session?.firstName ?? ""
            lastName = session?.lastName ?? ""
        }
        .alert("Editing your name requires re-verification", isPresented: $confirmsEditWhileVerified) {
            Button("Not now", role: .cancel) {}
            Button("Continue") { saveNameAndReVerify() }
        } message: {
            Text("You're verified as \(session?.firstName ?? "") \(session?.lastName ?? ""). Changing your name means we need to check your ID again before you can send.")
        }
        .fullScreenCover(item: $reVerify) { reVerify in
            ReVerifyView(model: reVerify)
        }
    }

    private var statusCard: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack(spacing: BSpacing.sm) {
                Ph(statusIcon, statusIconFill ? .fill : .regular, size: 22).foregroundStyle(statusColor).frame(width: 36)
                VStack(alignment: .leading, spacing: 2) {
                    Text(statusTitle).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(statusDetail).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: 0)
            }
            // Pending has nothing to act on yet: the simulated vendor decides
            // synchronously once submitted, there's no status to poll.
            if verification == .notStarted {
                PrimaryButton("Verify now", style: .secondary) { startVerification() }
            }
        }
        .padding(BSpacing.md)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    private var statusIcon: PhIcon {
        switch verification {
        case .verified: .shieldCheck
        case .pending: .clock
        case .notStarted: .identificationCard
        }
    }
    private var statusIconFill: Bool { verification != .notStarted }
    private var statusColor: Color {
        switch verification {
        case .verified: BColor.success
        case .pending: BColor.textPrimary
        case .notStarted: BColor.ink
        }
    }
    private var statusTitle: LocalizedStringKey {
        switch verification {
        case .verified: "Identity verified"
        case .pending: "Verification in review"
        case .notStarted: "Not verified yet"
        }
    }
    private var statusDetail: LocalizedStringKey {
        switch verification {
        case .verified: "Full sending limits are unlocked."
        case .pending: "Usually up to a day. We'll notify you when it's done."
        case .notStarted: "Verify to unlock sending. Takes about 2 minutes."
        }
    }

    private var nameSection: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Name").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
            field("First name", text: $firstName)
            field("Last name", text: $lastName)
            if verification == .verified {
                Text("Changing your name will ask you to verify again.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            PrimaryButton("Save", isLoading: false) { save() }
                .disabled(!nameChanged || firstName.trimmingCharacters(in: .whitespaces).isEmpty || lastName.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    private func field(_ title: LocalizedStringKey, text: Binding<String>) -> some View {
        TextField(title, text: text)
            .textInputAutocapitalization(.words)
            .autocorrectionDisabled()
            .bFont(.body)
            .padding(.horizontal, BSpacing.md)
            .frame(height: BSize.field)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .accessibilityLabel(Text(title))
    }

    private func save() {
        guard nameChanged else { return }
        if verification == .verified {
            confirmsEditWhileVerified = true
        } else {
            model.updateName(firstName: firstName.trimmingCharacters(in: .whitespaces), lastName: lastName.trimmingCharacters(in: .whitespaces))
        }
    }

    private func saveNameAndReVerify() {
        model.updateName(firstName: firstName.trimmingCharacters(in: .whitespaces), lastName: lastName.trimmingCharacters(in: .whitespaces))
        model.updateVerification(.notStarted)
        startVerification()
    }

    private func startVerification() {
        // StoredSession only keeps name and phone (see SessionStore.swift):
        // birth date and country aren't persisted past onboarding, so
        // there's nothing real to send here. The simulated vendor doesn't
        // check them, and a real Sumsub integration would pull identity
        // documents from its own session rather than this request body —
        // this is a placeholder until profile data is actually stored.
        let applicant = PersonalDetails(
            firstName: firstName.isEmpty ? "Unknown" : firstName, lastName: lastName.isEmpty ? "Unknown" : lastName,
            birthDay: 1, birthMonth: 1, birthYear: 1990, countryCode: "NL"
        )
        reVerify = ReVerifyViewModel(kyc: model.kycClient, applicant: applicant) { status in
            model.updateVerification(status)
        }
    }
}
