import AVFoundation
import XCTest
@testable import Borderless

final class VoiceWaveformTests: XCTestCase {
    /// A one-second tone that is silent for the first half and loud for the second.
    private func makeFile() throws -> URL {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("wave-\(UUID().uuidString).caf")
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 8_000, channels: 1, interleaved: false)!
        let frames: AVAudioFrameCount = 8_000
        let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames)!
        buffer.frameLength = frames
        for index in 0..<Int(frames) { buffer.floatChannelData![0][index] = index < 4_000 ? 0 : sin(Float(index) * 0.2) * 0.8 }
        let file = try AVAudioFile(forWriting: url, settings: format.settings)
        try file.write(from: buffer)
        return url
    }

    func testBarsFollowTheLoudnessOfTheRecording() throws {
        let bars = try XCTUnwrap(VoiceWaveform.levels(in: try makeFile(), count: 40))
        XCTAssertEqual(bars.count, 40)
        XCTAssertTrue(bars.allSatisfy { (0.12...1).contains($0) })
        XCTAssertEqual(bars.first, 0.12, "the quiet half sits at the minimum height")
        XCTAssertEqual(try XCTUnwrap(bars.last), 1, accuracy: 0.05, "the loud half reaches full height")
    }

    func testAnUnreadableFileStillGetsBarsSoTheBubbleKeepsItsWidth() {
        XCTAssertNil(VoiceWaveform.levels(in: URL(fileURLWithPath: "/nonexistent.m4a"), count: 40))
        let fallback = VoiceWaveform.placeholder(seed: "a.m4a", count: 40)
        XCTAssertEqual(fallback.count, 40)
        XCTAssertEqual(fallback, VoiceWaveform.placeholder(seed: "a.m4a", count: 40), "stable between renders")
        XCTAssertTrue(fallback.allSatisfy { (0.2...1).contains($0) })
    }
}
