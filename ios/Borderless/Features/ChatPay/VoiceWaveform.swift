import AVFoundation
import CoreGraphics
import Foundation

/// The bars drawn in a voice-note bubble. The chat library sizes the bubble
/// by how many bars it is given, so an empty waveform collapses it to a
/// button and a time. These come from the recording itself: loudness per slice
/// of the file, scaled so the loudest bar is full height.
@MainActor
enum VoiceWaveform {
    static let barCount = 40
    private static var cache: [URL: [CGFloat]] = [:]

    static func samples(for url: URL, count: Int = barCount) -> [CGFloat] {
        if let hit = cache[url] { return hit }
        let result = levels(in: url, count: count) ?? placeholder(seed: url.lastPathComponent, count: count)
        cache[url] = result
        return result
    }

    nonisolated static func levels(in url: URL, count: Int) -> [CGFloat]? {
        guard let file = try? AVAudioFile(forReading: url), file.length > 0 else { return nil }
        // A voice note is short; cap what is decoded so a stray long file can't stall the thread.
        let frames = AVAudioFrameCount(min(file.length, 4_000_000))
        guard let buffer = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: frames),
              (try? file.read(into: buffer, frameCount: frames)) != nil,
              let channel = buffer.floatChannelData?[0] else { return nil }
        let total = Int(buffer.frameLength)
        let step = total / count
        guard step > 0 else { return nil }
        let rms: [Float] = (0..<count).map { index in
            var sum: Float = 0
            for frame in (index * step)..<((index + 1) * step) { sum += channel[frame] * channel[frame] }
            return (sum / Float(step)).squareRoot()
        }
        guard let peak = rms.max(), peak > 0 else { return nil }
        return rms.map { max(CGFloat(0.12), CGFloat($0 / peak)) }
    }

    /// Stable, natural-looking bars when the file can't be read, so the bubble still has a sensible width.
    nonisolated static func placeholder(seed: String, count: Int) -> [CGFloat] {
        var state = UInt64(truncatingIfNeeded: seed.utf8.reduce(5381) { ($0 &* 33) &+ Int($1) }) | 1
        return (0..<count).map { _ in
            state = state &* 6364136223846793005 &+ 1442695040888963407
            return CGFloat(0.2 + 0.8 * Double(state >> 33) / Double(UInt64(1) << 31))
        }
    }
}
