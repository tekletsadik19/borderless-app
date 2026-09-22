import AVFoundation
import BorderlessNetworking
import Foundation
import Observation

/// The one system prompt this feature needs, behind a protocol so tests
/// never hit a real permission alert (same pattern as `PermissionsClient`).
protocol MicrophonePermissionClient: Sendable {
    func requestMicrophone() async -> Bool
}

struct SystemMicrophonePermissionClient: MicrophonePermissionClient {
    func requestMicrophone() async -> Bool {
        await withCheckedContinuation { continuation in
            AVAudioApplication.requestRecordPermission { granted in continuation.resume(returning: granted) }
        }
    }
}

struct GrantingMicrophonePermissionClient: MicrophonePermissionClient {
    func requestMicrophone() async -> Bool { true }
}

/// Records a voice note to a temporary file and plays one back — a real
/// microphone recording, not simulated, since no partner sits behind it.
@MainActor @Observable
final class VoiceRecorder: NSObject {
    enum State: Equatable { case idle, recording(elapsed: TimeInterval), playing(id: String) }

    private(set) var state: State = .idle
    private(set) var permissionDenied = false
    private var recorder: AVAudioRecorder?
    private var player: AVAudioPlayer?
    private var timer: Timer?
    private var startedAt: Date?
    private let permissions: any MicrophonePermissionClient

    init(permissions: any MicrophonePermissionClient = SystemMicrophonePermissionClient()) {
        self.permissions = permissions
    }

    var isRecording: Bool { if case .recording = state { true } else { false } }

    func startRecording() async {
        guard await permissions.requestMicrophone() else { permissionDenied = true; return }
        let session = AVAudioSession.sharedInstance()
        try? session.setCategory(.playAndRecord, mode: .default)
        try? session.setActive(true)
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("\(UUID().uuidString).m4a")
        let settings: [String: Any] = [
            AVFormatIDKey: Int(kAudioFormatMPEG4AAC),
            AVSampleRateKey: 44_100,
            AVNumberOfChannelsKey: 1,
            AVEncoderAudioQualityKey: AVAudioQuality.medium.rawValue,
        ]
        guard let recorder = try? AVAudioRecorder(url: url, settings: settings) else { return }
        self.recorder = recorder
        recorder.record()
        startedAt = .now
        state = .recording(elapsed: 0)
        timer = Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { [weak self] _ in
            Task { @MainActor in
                guard let self, let startedAt = self.startedAt else { return }
                self.state = .recording(elapsed: Date().timeIntervalSince(startedAt))
            }
        }
    }

    /// Returns the file and duration, or nil if it was too short to keep (a stray tap).
    func stopRecording() -> (url: URL, duration: TimeInterval)? {
        timer?.invalidate()
        timer = nil
        guard let recorder, let startedAt else { state = .idle; return nil }
        recorder.stop()
        let duration = Date().timeIntervalSince(startedAt)
        self.recorder = nil
        self.startedAt = nil
        state = .idle
        guard duration >= 1 else {
            try? FileManager.default.removeItem(at: recorder.url)
            return nil
        }
        return (recorder.url, duration)
    }

    func cancelRecording() {
        timer?.invalidate()
        timer = nil
        if let recorder { recorder.stop(); try? FileManager.default.removeItem(at: recorder.url) }
        recorder = nil
        startedAt = nil
        state = .idle
    }

    func togglePlayback(_ note: ChatPayVoiceNote) {
        if case .playing(let id) = state, id == note.id {
            player?.stop()
            state = .idle
            return
        }
        player?.stop()
        guard let player = try? AVAudioPlayer(contentsOf: note.fileURL) else { return }
        self.player = player
        player.delegate = self
        try? AVAudioSession.sharedInstance().setCategory(.playback)
        player.play()
        state = .playing(id: note.id)
    }
}

extension VoiceRecorder: AVAudioPlayerDelegate {
    nonisolated func audioPlayerDidFinishPlaying(_ player: AVAudioPlayer, successfully flag: Bool) {
        Task { @MainActor in self.state = .idle }
    }
}
