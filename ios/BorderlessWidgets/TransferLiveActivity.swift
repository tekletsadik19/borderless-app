import ActivityKit
import AppIntents
import SwiftUI
import WidgetKit

/// Lock screen banner and Dynamic Island for a transfer in flight.
struct TransferLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: TransferActivityAttributes.self) { context in
            LockScreenView(attributes: context.attributes, state: context.state)
                .padding(16)
                .activityBackgroundTint(Color(.systemBackground))
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    StatusGlyph(phase: context.state.phase).font(.title2)
                }
                DynamicIslandExpandedRegion(.center) {
                    Text(context.state.headline).font(.headline).lineLimit(1)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(spacing: 8) {
                        StageBar(stage: context.state.stage, phase: context.state.phase)
                        TransferActions(attributes: context.attributes, state: context.state)
                    }
                }
            } compactLeading: {
                StatusGlyph(phase: context.state.phase)
            } compactTrailing: {
                Text("\(min(context.state.stage + 1, TransferActivityAttributes.stageCount))/\(TransferActivityAttributes.stageCount)")
                    .font(.caption2.monospacedDigit())
            } minimal: {
                StatusGlyph(phase: context.state.phase)
            }
            .keylineTint(phaseTint(for: context.state.phase))
        }
    }
}

private struct LockScreenView: View {
    let attributes: TransferActivityAttributes
    let state: TransferActivityAttributes.ContentState

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                StatusGlyph(phase: state.phase)
                Text(state.headline).font(.headline)
                Spacer(minLength: 0)
            }
            StageBar(stage: state.stage, phase: state.phase)
            TransferActions(attributes: attributes, state: state)
        }
    }
}

/// Cancel while the money can still be stopped; a link to the receipt once it
/// has arrived. Both are deliberate taps: Cancel needs the phone unlocked.
private struct TransferActions: View {
    let attributes: TransferActivityAttributes
    let state: TransferActivityAttributes.ContentState

    var body: some View {
        if state.canCancel {
            Button(intent: CancelTransferIntent(transferID: attributes.transferID)) {
                Label(state.cancelLabel, systemImage: "xmark.circle")
                    .font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .tint(.red)
        } else if state.phase == .delivered, let url = URL(string: "borderless://receipt/\(attributes.transferID)") {
            Link(destination: url) {
                Label(state.receiptLabel, systemImage: "doc.text")
                    .font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
        }
    }
}

/// Four segments, filled up to the current stage.
private struct StageBar: View {
    let stage: Int
    let phase: TransferActivityAttributes.ContentState.Phase

    var body: some View {
        HStack(spacing: 4) {
            ForEach(0..<TransferActivityAttributes.stageCount, id: \.self) { index in
                Capsule()
                    .fill((index <= stage) ? phaseTint(for: phase) : Color.secondary.opacity(0.3))
                    .frame(height: 6)
            }
        }
        .accessibilityHidden(true)
    }
}

private struct StatusGlyph: View {
    let phase: TransferActivityAttributes.ContentState.Phase

    var body: some View {
        Image(systemName: symbol).foregroundStyle(phaseTint(for: phase))
    }

    private var symbol: String {
        switch phase {
        case .inProgress: "paperplane.fill"
        case .delivered: "checkmark.circle.fill"
        case .stopped: "arrow.uturn.backward.circle.fill"
        }
    }
}

private func phaseTint(for phase: TransferActivityAttributes.ContentState.Phase) -> Color {
    switch phase {
    case .inProgress: .accentColor
    case .delivered: .green
    case .stopped: .orange
    }
}
