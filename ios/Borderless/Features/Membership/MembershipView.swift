import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Premium (#41): fee-free sends, better rates, priority support — the
/// briefing's own first post-launch revenue line, layered on top of an
/// already-complete free product rather than gating it.
struct MembershipView: View {
    let model: MembershipViewModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    header
                    benefits
                    action
                }
                .padding(.horizontal, BSpacing.lg)
                .padding(.vertical, BSpacing.lg)
            }
            .background(BColor.background)
            .navigationTitle(Text("Premium"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
        }
        .task { await model.load() }
    }

    private var isPremium: Bool { model.membership?.isPremium ?? false }

    private var header: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Ph(.star, .fill, size: 40).foregroundStyle(BColor.gold)
            Text(isPremium ? "You're on Premium" : "Go Premium").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
            Text(isPremium ? "Every transfer fee is waived while your plan is active." : "Fee-free transfers, better rates, and priority human support.")
                .bFont(.body).foregroundStyle(BColor.textSecondary)
        }
    }

    private var benefits: some View {
        VStack(spacing: 0) {
            benefit(.paperPlaneTilt, "Fee-free transfers", "No transfer fee on any send, any amount.")
            Divider().overlay(BColor.separator)
            benefit(.globe, "Better rates", "The fee waiver means more of what you send actually converts.")
            Divider().overlay(BColor.separator)
            benefit(.users, "Priority support", "Your messages route to the front of the queue.")
        }
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    private func benefit(_ icon: PhIcon, _ title: LocalizedStringKey, _ detail: LocalizedStringKey) -> some View {
        HStack(spacing: BSpacing.sm) {
            Ph(icon, .fill, size: 20).foregroundStyle(BColor.accent).frame(width: 32)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(detail).bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: 0)
        }
        .padding(BSpacing.sm)
        .frame(minHeight: BSize.row)
    }

    private var action: some View {
        Group {
            if isPremium {
                PrimaryButton("Cancel Premium", style: .secondary, isLoading: model.isLoading) { Task { await model.cancel() } }
            } else {
                PrimaryButton("Upgrade to Premium", isLoading: model.isLoading) { Task { await model.upgrade() } }
            }
        }
    }
}
