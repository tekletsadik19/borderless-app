package com.borderless.android.send

/** The four-step timeline on the tracking screen (iOS `TrackerStage`). */
enum class TrackerStage { Safety, Collecting, Sending, Delivered }

enum class TrackerMark { Done, Active, Pending, Failed }

/** Pure, so the mapping from a transfer's status to the timeline can be tested without a screen (iOS `TrackerTimeline`). */
object TrackerTimeline {
    fun mark(stage: TrackerStage, status: TransferStatus): TrackerMark = when (status) {
        TransferStatus.Delivered -> TrackerMark.Done
        // The payout is what failed; the money had already been collected.
        TransferStatus.Failed -> when {
            stage.ordinal < TrackerStage.Sending.ordinal -> TrackerMark.Done
            stage == TrackerStage.Sending -> TrackerMark.Failed
            else -> TrackerMark.Pending
        }
        // We don't know which step the sender stopped at, so no step is claimed. A cancel is not an error.
        TransferStatus.Cancelled -> TrackerMark.Pending
        TransferStatus.Created, TransferStatus.Paid, TransferStatus.Sending -> {
            val active = if (status == TransferStatus.Created) TrackerStage.Collecting else TrackerStage.Sending
            when {
                stage.ordinal < active.ordinal -> TrackerMark.Done
                stage == active -> TrackerMark.Active
                else -> TrackerMark.Pending
            }
        }
    }
}
