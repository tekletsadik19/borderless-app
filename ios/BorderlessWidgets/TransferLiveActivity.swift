import ActivityKit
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
                    StageBar(stage: context.state.stage, phase: context.state.phase)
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
        }
        .accessibilityElement(children: .combine)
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
